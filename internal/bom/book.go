package bom

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

const isoDay = "2006-01-02"

// Material is one thing bought in. It has one unit for good: stock, deliveries
// and the purchase list are all in it, so a count can never change its meaning.
type Material struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Unit string `json:"unit"`
	// Stock is empty when nobody has counted it, which is not the same as "0".
	Stock     string `json:"stock"`
	CountedOn string `json:"countedOn"`
	// OnOrder is bought but not yet on the shelf, and so not in Stock.
	OnOrder    string `json:"onOrder"`
	ExpectedOn string `json:"expectedOn"`
	// LeadDays is calendar days from ordering to arrival; nil means not known.
	LeadDays *int `json:"leadDays"`
}

// Line is one material in a design.
type Line struct {
	MaterialID int    `json:"materialId"`
	Qty        string `json:"qty"`
	Unit       string `json:"unit"`
	// Waste is a percentage added on top: 10 turns 100 g into 110 g.
	Waste string `json:"waste"`
}

// Design is a bill of materials. The line quantities make Makes pieces.
type Design struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Makes int    `json:"makes"`
	Lines []Line `json:"lines"`
}

// OrderLine is how many pieces of a design still need material from the shelf.
type OrderLine struct {
	DesignID int `json:"designId"`
	Pieces   int `json:"pieces"`
}

// Order is one production order. StartOn is the day work starts, when all of
// its materials have to be in hand; it is not the customer's delivery date.
type Order struct {
	ID      int         `json:"id"`
	Name    string      `json:"name"`
	StartOn string      `json:"startOn"`
	Lines   []OrderLine `json:"lines"`
}

// Book is everything the user typed in.
type Book struct {
	NextID    int        `json:"nextId"`
	Materials []Material `json:"materials"`
	Designs   []Design   `json:"designs"`
	Orders    []Order    `json:"orders"`
}

// New is an empty book.
func New() *Book {
	return &Book{NextID: 1, Materials: []Material{}, Designs: []Design{}, Orders: []Order{}}
}

func (m Material) key() (int, string) { return m.ID, m.Name }
func (d Design) key() (int, string)   { return d.ID, d.Name }
func (o Order) key() (int, string)    { return o.ID, o.Name }

type keyed interface{ key() (int, string) }

func find[T keyed](items []T, id int) *T {
	for i := range items {
		if got, _ := items[i].key(); got == id {
			return &items[i]
		}
	}
	return nil
}

// checkKeys refuses two entries that a person would read as the same one: a
// material listed twice splits its demand, an order entered twice doubles it.
func checkKeys[T keyed](what string, items []T, nextID int) error {
	ids, names := map[int]bool{}, map[string]string{}
	for _, item := range items {
		id, name := item.key()
		if name == "" {
			return fmt.Errorf("the %s needs a name", what)
		}
		if len([]rune(name)) > 120 {
			return fmt.Errorf("the %s name is longer than 120 characters", what)
		}
		if id < 1 || id >= nextID || ids[id] {
			return fmt.Errorf("%s %q has a bad id %d", what, name, id)
		}
		folded := fold(name)
		if folded == "" {
			return fmt.Errorf("the %s name %q needs a letter or a number", what, name)
		}
		if other, dup := names[folded]; dup {
			return fmt.Errorf("%q is already on the %s list, and %q would be read as the same one (case, spaces and punctuation are not compared)", other, what, name)
		}
		ids[id], names[folded] = true, name
	}
	return nil
}

// fold is a name as a person reads it: "4 mm Wood-Beads" and "4mm wood beads"
// are one material, so case, spaces and punctuation are left out.
func fold(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
}

// Validate checks the whole book. It runs on every load and after every change,
// so the planner never sees a quantity or a reference it cannot read.
func (b *Book) Validate() error {
	return errors.Join(b.checkMaterials(), b.checkDesigns(), b.checkOrders())
}

func (b *Book) checkMaterials() error {
	if err := checkKeys("material", b.Materials, b.NextID); err != nil {
		return err
	}
	for _, m := range b.Materials {
		bad := func(err error) error { return fmt.Errorf("material %q: %w", m.Name, err) }
		if _, err := findUnit(m.Unit); err != nil {
			return bad(err)
		}
		if m.Stock != "" {
			if _, err := parseQty(m.Stock, stockPlaces(m.Unit)); err != nil {
				return bad(fmt.Errorf("stock in %s: %w", m.Unit, err))
			}
			if _, err := parseDay(m.CountedOn); err != nil {
				return bad(fmt.Errorf("say which day the stock was counted: %w", err))
			}
		} else if m.CountedOn != "" {
			return bad(errors.New("there is a count date but no stock figure; type 0 if you counted none"))
		}
		if m.OnOrder != "" {
			q, err := parseQty(m.OnOrder, stockPlaces(m.Unit))
			if err != nil {
				return bad(fmt.Errorf("already ordered, in %s: %w", m.Unit, err))
			}
			if q.Sign() == 0 {
				return bad(errors.New("leave the already-ordered box empty if nothing is on its way"))
			}
			if _, err := parseDay(m.ExpectedOn); err != nil {
				return bad(fmt.Errorf("say which day the delivery is expected: %w", err))
			}
		} else if m.ExpectedOn != "" {
			return bad(errors.New("there is a delivery date but no quantity on order"))
		}
		if m.LeadDays != nil && (*m.LeadDays < 0 || *m.LeadDays > 730) {
			return bad(errors.New("lead time must be from 0 to 730 days"))
		}
	}
	return nil
}

func (b *Book) checkDesigns() error {
	if err := checkKeys("design", b.Designs, b.NextID); err != nil {
		return err
	}
	for _, d := range b.Designs {
		bad := func(err error) error { return fmt.Errorf("design %q: %w", d.Name, err) }
		if d.Makes < 1 || d.Makes > 100000 {
			return bad(errors.New("the number of pieces the list makes must be from 1 to 100000"))
		}
		if len(d.Lines) == 0 {
			return bad(errors.New("add at least one material, or an order for it would look as if it needed nothing"))
		}
		seen := map[int]bool{}
		for _, l := range d.Lines {
			m := find(b.Materials, l.MaterialID)
			if m == nil {
				return bad(errors.New("choose a material on every line"))
			}
			if seen[m.ID] {
				return bad(fmt.Errorf("%s is listed twice; put the total on one line", m.Name))
			}
			seen[m.ID] = true
			q, err := parseQty(l.Qty, 6)
			if err != nil {
				return bad(fmt.Errorf("%s: %w", m.Name, err))
			}
			if q.Sign() == 0 {
				return bad(fmt.Errorf("%s: the quantity is 0", m.Name))
			}
			if _, err := convert(q, l.Unit, m.Unit); err != nil {
				return bad(fmt.Errorf("%s is kept in %s: %w", m.Name, m.Unit, err))
			}
			if l.Waste == "" {
				return bad(fmt.Errorf("%s: type the extra for waste, or 0 if the quantity already includes it", m.Name))
			}
			w, err := parseQty(l.Waste, 2)
			if err != nil {
				return bad(fmt.Errorf("%s, extra for waste: %w", m.Name, err))
			}
			if w.Cmp(rat("900")) > 0 {
				return bad(fmt.Errorf("%s: extra for waste cannot be more than 900%%", m.Name))
			}
		}
	}
	return nil
}

func (b *Book) checkOrders() error {
	if err := checkKeys("order", b.Orders, b.NextID); err != nil {
		return err
	}
	for _, o := range b.Orders {
		bad := func(err error) error { return fmt.Errorf("order %q: %w", o.Name, err) }
		if _, err := parseDay(o.StartOn); err != nil {
			return bad(fmt.Errorf("say which day work starts: %w", err))
		}
		if len(o.Lines) == 0 {
			return bad(errors.New("add at least one design"))
		}
		seen := map[int]bool{}
		for _, l := range o.Lines {
			d := find(b.Designs, l.DesignID)
			if d == nil {
				return bad(errors.New("choose a design on every line"))
			}
			if seen[d.ID] {
				return bad(fmt.Errorf("%s is listed twice; put the total on one line", d.Name))
			}
			seen[d.ID] = true
			if l.Pieces < 1 || l.Pieces > 1000000 {
				return bad(fmt.Errorf("%s: pieces must be from 1 to 1000000", d.Name))
			}
		}
	}
	return nil
}

func parseDay(s string) (time.Time, error) {
	t, err := time.Parse(isoDay, s)
	if err != nil || t.Year() < 2000 || t.Year() > 2100 {
		return time.Time{}, fmt.Errorf("%q is not a date", s)
	}
	return t, nil
}

// put adds an entry (id 0) or replaces the one with its id.
func put[T keyed](b *Book, what string, items *[]T, item T, setID func(*T, int)) (T, error) {
	id, _ := item.key()
	if id == 0 {
		setID(&item, b.NextID)
		b.NextID++
		*items = append(*items, item)
	} else if at := find(*items, id); at != nil {
		*at = item
	} else {
		return item, fmt.Errorf("that %s is no longer here; reload the page", what)
	}
	return item, b.Validate()
}

// PutMaterial adds or replaces a material.
func (b *Book) PutMaterial(m Material, today time.Time) (Material, error) {
	m.Name = strings.TrimSpace(m.Name)
	if old := find(b.Materials, m.ID); old != nil && old.Unit != m.Unit {
		return m, fmt.Errorf("%s is kept in %s and that cannot change, or its stock would mean something else; add a new material instead", old.Name, old.Unit)
	}
	if day, err := parseDay(m.CountedOn); err == nil && day.After(today) {
		return m, fmt.Errorf("material %q: the stock count is dated in the future", m.Name)
	}
	return put(b, "material", &b.Materials, m, func(m *Material, id int) { m.ID = id })
}

// PutDesign adds or replaces a design.
func (b *Book) PutDesign(d Design) (Design, error) {
	d.Name = strings.TrimSpace(d.Name)
	return put(b, "design", &b.Designs, d, func(d *Design, id int) { d.ID = id })
}

// PutOrder adds or replaces an order.
func (b *Book) PutOrder(o Order) (Order, error) {
	o.Name = strings.TrimSpace(o.Name)
	return put(b, "order", &b.Orders, o, func(o *Order, id int) { o.ID = id })
}

// DeleteMaterial removes a material that no design uses.
func (b *Book) DeleteMaterial(id int) error {
	for _, d := range b.Designs {
		if slices.ContainsFunc(d.Lines, func(l Line) bool { return l.MaterialID == id }) {
			return fmt.Errorf("the design %q uses this material; take it out of the design first", d.Name)
		}
	}
	return remove("material", &b.Materials, id)
}

// DeleteDesign removes a design that no order asks for.
func (b *Book) DeleteDesign(id int) error {
	for _, o := range b.Orders {
		if slices.ContainsFunc(o.Lines, func(l OrderLine) bool { return l.DesignID == id }) {
			return fmt.Errorf("the order %q asks for this design; take it out of the order first", o.Name)
		}
	}
	return remove("design", &b.Designs, id)
}

// DeleteOrder removes an order, and its demand with it.
func (b *Book) DeleteOrder(id int) error { return remove("order", &b.Orders, id) }

func remove[T keyed](what string, items *[]T, id int) error {
	if find(*items, id) == nil {
		return fmt.Errorf("that %s is no longer here; reload the page", what)
	}
	*items = slices.DeleteFunc(*items, func(item T) bool { got, _ := item.key(); return got == id })
	return nil
}
