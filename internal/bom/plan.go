package bom

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
)

// Flag is one thing the user has to know before trusting a row.
type Flag struct {
	Code string `json:"code"` // late, today, no-lead-time, not-counted, chase
	Text string `json:"text"`
}

// Use is one order line's share of a material, so a total can be checked by hand.
type Use struct {
	Order   string `json:"order"`
	StartOn string `json:"startOn"`
	Design  string `json:"design"`
	Pieces  int    `json:"pieces"`
	Qty     string `json:"qty"`
}

// Row is one material across every order. Quantities are in the material's unit.
type Row struct {
	ID        int    `json:"materialId"`
	Material  string `json:"material"`
	Unit      string `json:"unit"`
	Needed    string `json:"needed"`
	Stock     string `json:"stock"` // empty: never counted
	CountedOn string `json:"countedOn"`
	OnOrder   string `json:"onOrder"`
	Expected  string `json:"expectedOn"`
	Buy       string `json:"buy"` // "0" when nothing has to be bought
	NeededBy  string `json:"neededBy"`
	LeadDays  *int   `json:"leadDays"`
	OrderBy   string `json:"orderBy"`
	DaysLeft  int    `json:"daysLeft"`
	Flags     []Flag `json:"flags"`
	Uses      []Use  `json:"uses"`
}

// Plan is the purchase list and everything it rests on.
type Plan struct {
	Today    string   `json:"today"`
	Orders   []string `json:"orders"`
	Level    string   `json:"level"` // empty, bad, warn, ok
	Headline string   `json:"headline"`
	Buy      []Row    `json:"buy"`
	Covered  []Row    `json:"covered"`
}

type demand struct {
	order string
	start time.Time
	qty   *big.Rat
}

func days(from, to time.Time) int { return int(to.Sub(from).Hours() / 24) }

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// Plan explodes every order into materials and nets the total against one shelf.
// All orders are always planned together: planned one at a time, two orders
// would each be told that the same stock is theirs. The order whose work starts
// first draws first. The book must have passed Validate.
func (b *Book) Plan(today time.Time) (Plan, error) {
	p := Plan{Today: today.Format(isoDay), Orders: []string{}, Buy: []Row{}, Covered: []Row{}}
	if err := b.Validate(); err != nil {
		return p, err
	}
	orders := slices.Clone(b.Orders)
	slices.SortStableFunc(orders, func(x, y Order) int { return strings.Compare(x.StartOn, y.StartOn) })

	needs, uses := map[int][]demand{}, map[int][]Use{}
	for _, o := range orders {
		p.Orders = append(p.Orders, o.Name)
		start, err := parseDay(o.StartOn)
		if err != nil {
			return p, err
		}
		for _, ol := range o.Lines {
			d := find(b.Designs, ol.DesignID)
			for _, l := range d.Lines {
				m := find(b.Materials, l.MaterialID)
				q, err := lineNeed(l, m.Unit, ol.Pieces, d.Makes)
				if err != nil {
					return p, err
				}
				needs[m.ID] = append(needs[m.ID], demand{o.Name, start, q})
				uses[m.ID] = append(uses[m.ID], Use{o.Name, o.StartOn, d.Name, ol.Pieces, show(q, m.Unit)})
			}
		}
	}

	for _, m := range b.Materials {
		if len(needs[m.ID]) == 0 {
			continue
		}
		row, err := m.net(needs[m.ID], today)
		if err != nil {
			return p, err
		}
		row.Uses = uses[m.ID]
		if row.Buy == "0" {
			p.Covered = append(p.Covered, row)
		} else {
			p.Buy = append(p.Buy, row)
		}
	}
	// Most urgent first. An unknown order-by date is empty and so sorts to the top.
	slices.SortStableFunc(p.Buy, func(x, y Row) int { return strings.Compare(x.OrderBy, y.OrderBy) })
	// A covered material with a warning must not sit below the ones that are fine.
	slices.SortStableFunc(p.Covered, func(x, y Row) int { return len(y.Flags) - len(x.Flags) })
	p.summarise()
	return p, nil
}

// lineNeed is quantity x (1 + waste%) x pieces / pieces-per-list, in the
// material's own unit and unrounded. Rounding each piece would drift by hundreds
// of times the rounding step on a large order.
func lineNeed(l Line, unit string, pieces, makes int) (*big.Rat, error) {
	q, err := parseQty(l.Qty, 6)
	if err != nil {
		return nil, err
	}
	w, err := parseQty(l.Waste, 2)
	if err != nil {
		return nil, err
	}
	w.Quo(w, big.NewRat(100, 1))
	q.Mul(q, w.Add(w, big.NewRat(1, 1)))
	q.Mul(q, big.NewRat(int64(pieces), int64(makes)))
	return convert(q, l.Unit, unit)
}

// net sets one material's demand, in the order work starts, against the shelf
// and any delivery on its way.
func (m Material) net(needs []demand, today time.Time) (Row, error) {
	row := Row{ID: m.ID, Material: m.Name, Unit: m.Unit, Stock: m.Stock, CountedOn: m.CountedOn,
		OnOrder: m.OnOrder, Expected: m.ExpectedOn, LeadDays: m.LeadDays, Buy: "0", Flags: []Flag{}}
	stock, coming := new(big.Rat), new(big.Rat)
	var expected time.Time
	var err error
	if m.Stock != "" {
		if stock, err = parseQty(m.Stock, stockPlaces(m.Unit)); err != nil {
			return row, err
		}
	}
	if m.OnOrder != "" {
		if coming, err = parseQty(m.OnOrder, stockPlaces(m.Unit)); err != nil {
			return row, err
		}
		if expected, err = parseDay(m.ExpectedOn); err != nil {
			return row, err
		}
	}
	supply := new(big.Rat).Add(stock, coming)

	total := new(big.Rat)
	var short, waiting *demand // first order the purchase is for; first one a delivery fails
	for i, d := range needs {
		total.Add(total, d.qty)
		if short == nil && total.Cmp(supply) > 0 {
			short = &needs[i]
		}
		if waiting == nil && coming.Sign() > 0 && total.Cmp(stock) > 0 && (expected.Before(today) || expected.After(d.start)) {
			waiting = &needs[i]
		}
	}
	row.Needed = show(total, m.Unit)

	flag := func(code, format string, args ...any) {
		row.Flags = append(row.Flags, Flag{code, fmt.Sprintf(format, args...)})
	}
	if short != nil {
		row.Buy = show(new(big.Rat).Sub(total, supply), m.Unit)
		row.NeededBy = short.start.Format(isoDay)
		if m.LeadDays == nil {
			flag("no-lead-time", "No lead time set, so there is no order-by date. Ask the supplier.")
		} else {
			by := short.start.AddDate(0, 0, -*m.LeadDays)
			row.OrderBy, row.DaysLeft = by.Format(isoDay), days(today, by)
			switch {
			case row.DaysLeft < 0:
				flag("late", "Too late for %s: ordered today it arrives about %s, %s after work starts.",
					short.order, today.AddDate(0, 0, *m.LeadDays).Format("2 Jan 2006"), plural(-row.DaysLeft, "day", "days"))
			case row.DaysLeft == 0:
				flag("today", "Order today, or it will be late for %s.", short.order)
			}
		}
	}
	if m.Stock == "" {
		flag("not-counted", "Stock never counted. This row assumes you have none.")
	}
	if waiting != nil {
		if expected.Before(today) {
			flag("chase", "The delivery of %s %s was expected on %s. Chase it, or add it to stock if it came: %s depends on it.",
				m.OnOrder, m.Unit, expected.Format("2 Jan 2006"), waiting.order)
		} else {
			flag("chase", "The delivery of %s %s on %s comes after work starts on %s (%s).",
				m.OnOrder, m.Unit, expected.Format("2 Jan 2006"), waiting.order, waiting.start.Format("2 Jan 2006"))
		}
	}
	return row, nil
}

func (p *Plan) summarise() {
	if len(p.Orders) == 0 {
		p.Level, p.Headline = "empty", "No orders entered, so nothing has been planned."
		return
	}
	rows := map[string]int{}
	for _, r := range slices.Concat(p.Buy, p.Covered) {
		for _, f := range r.Flags {
			rows[f.Code]++
		}
	}
	parts := []string{plural(len(p.Buy), "material to buy", "materials to buy")}
	if len(p.Buy) == 0 {
		parts[0] = "Nothing to buy, going by the figures you typed in"
	}
	for _, c := range []struct{ code, one, many string }{
		{"late", "cannot arrive in time", "cannot arrive in time"},
		{"today", "must be ordered today", "must be ordered today"},
		{"chase", "is waiting on a late delivery", "are waiting on late deliveries"},
		{"no-lead-time", "has no lead time", "have no lead time"},
		{"not-counted", "was never counted", "were never counted"},
	} {
		if n := rows[c.code]; n > 0 {
			parts = append(parts, plural(n, c.one, c.many))
		}
	}
	p.Headline = strings.Join(parts, ". ") + "."
	switch {
	case rows["late"]+rows["chase"] > 0:
		p.Level = "bad"
	case len(rows) > 0 || len(p.Buy) > 0:
		p.Level = "warn"
	default:
		p.Level = "ok"
	}
}
