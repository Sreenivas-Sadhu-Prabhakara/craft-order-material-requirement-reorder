package bom

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
	"time"
)

func day(s string) time.Time {
	t, err := parseDay(s)
	if err != nil {
		panic(err)
	}
	return t
}

func lead(n int) *int { return &n }

var today = day("2026-12-22")

// must builds a valid book: material 1 is yarn kept in kg, material 2 is clasps.
func must(t *testing.T, change func(b *Book)) *Book {
	t.Helper()
	b := New()
	b.NextID = 100
	b.Materials = []Material{
		{ID: 1, Name: "Cotton yarn", Unit: "kg", Stock: "2", CountedOn: "2026-12-20", LeadDays: lead(7)},
		{ID: 2, Name: "Clasp", Unit: "pcs", Stock: "0", CountedOn: "2026-12-20", LeadDays: lead(3)},
	}
	b.Designs = []Design{
		{ID: 10, Name: "Shawl", Makes: 1, Lines: []Line{{1, "250", "g", "10"}}},
		{ID: 11, Name: "Bag", Makes: 1, Lines: []Line{{1, "0.4", "kg", "0"}, {2, "2", "pcs", "5"}}},
	}
	b.Orders = []Order{{ID: 20, Name: "Fair", StartOn: "2027-01-10", Lines: []OrderLine{{10, 20}, {11, 9}}}}
	if change != nil {
		change(b)
	}
	if err := b.Validate(); err != nil {
		t.Fatalf("the test book is invalid: %v", err)
	}
	return b
}

func plan(t *testing.T, b *Book) Plan {
	t.Helper()
	p, err := b.Plan(today)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func row(t *testing.T, p Plan, name string) Row {
	t.Helper()
	for _, r := range append(append([]Row{}, p.Buy...), p.Covered...) {
		if r.Material == name {
			return r
		}
	}
	t.Fatalf("%s is not in the plan", name)
	return Row{}
}

func codes(r Row) string {
	out := []string{}
	for _, f := range r.Flags {
		out = append(out, f.Code)
	}
	return strings.Join(out, " ")
}

// By hand: 20 shawls x 250 g x 1.10 = 5.5 kg; 9 bags x 0.4 kg = 3.6 kg; total 9.1.
// Less 2 kg on the shelf = 7.1. Clasps 9 x 2 x 1.05 = 18.9, so 19 whole clasps.
func TestExplodesMixedUnitsAcrossDesigns(t *testing.T) {
	p := plan(t, must(t, nil))
	yarn, clasp := row(t, p, "Cotton yarn"), row(t, p, "Clasp")
	if yarn.Needed != "9.1" || yarn.Buy != "7.1" {
		t.Errorf("yarn needed %s, buy %s; want 9.1 and 7.1", yarn.Needed, yarn.Buy)
	}
	if clasp.Needed != "19" || clasp.Buy != "19" {
		t.Errorf("clasps needed %s, buy %s; want 19", clasp.Needed, clasp.Buy)
	}
	if yarn.OrderBy != "2027-01-03" || yarn.DaysLeft != 12 || codes(yarn) != "" {
		t.Errorf("yarn order by %s, %d days left, flags %q", yarn.OrderBy, yarn.DaysLeft, codes(yarn))
	}
	if len(yarn.Uses) != 2 || yarn.Uses[0].Qty != "5.5" || yarn.Uses[1].Qty != "3.6" {
		t.Errorf("the working does not add up: %+v", yarn.Uses)
	}
}

func TestRoundsOnceAtTheEndAndNeverDown(t *testing.T) {
	// One gram makes 3 pieces, 1000 pieces: 333.333... g, shown as 333.334.
	// Rounding each piece up to 0.334 would have said 334.
	b := must(t, func(b *Book) {
		b.Materials[0] = Material{ID: 1, Name: "Dye", Unit: "g", Stock: "0", CountedOn: "2026-12-20"}
		b.Designs = []Design{{ID: 10, Name: "Scarf", Makes: 3, Lines: []Line{{1, "1", "g", "0"}}}}
		b.Orders[0].Lines = []OrderLine{{10, 1000}}
	})
	if got := row(t, plan(t, b), "Dye").Needed; got != "333.334" {
		t.Errorf("needed %s, want 333.334", got)
	}
}

func TestExactStockIsNotShortByAFloatError(t *testing.T) {
	// 0.1 + 0.2 kg against 0.3 kg: binary floats call this short.
	b := must(t, func(b *Book) {
		b.Materials[0].Stock = "0.3"
		b.Designs = []Design{
			{ID: 10, Name: "A", Makes: 1, Lines: []Line{{1, "0.1", "kg", "0"}}},
			{ID: 11, Name: "B", Makes: 1, Lines: []Line{{1, "0.2", "kg", "0"}}},
		}
		b.Orders[0].Lines = []OrderLine{{10, 1}, {11, 1}}
	})
	p := plan(t, b)
	if len(p.Buy) != 0 || p.Level != "ok" {
		t.Errorf("buy %+v, level %s; the stock is exactly enough", p.Buy, p.Level)
	}
}

func TestImperialUnitsConvertExactly(t *testing.T) {
	for _, c := range []struct{ qty, from, to, want string }{
		{"100", "yard", "m", "91.44"}, {"10", "inch", "cm", "25.4"}, {"1", "ft", "cm", "30.48"},
		{"1", "lb", "g", "453.593"}, {"16", "oz", "lb", "1"}, {"10000", "sq ft", "sq m", "929.031"},
		{"1500", "ml", "litre", "1.5"},
	} {
		q, err := convert(rat(c.qty), c.from, c.to)
		if err != nil {
			t.Fatal(err)
		}
		if got := show(q, c.to); got != c.want {
			t.Errorf("%s %s = %s %s, want %s", c.qty, c.from, got, c.to, c.want)
		}
	}
	if _, err := convert(rat("1"), "g", "m"); err == nil {
		t.Error("turned grams into metres")
	}
}

func TestOneShelfIsNotPromisedToTwoOrders(t *testing.T) {
	b := must(t, func(b *Book) {
		b.Materials[0].Stock = "6"
		b.Designs[0].Lines[0].Waste = "0"
		b.Orders = []Order{ // entered out of order: the later start came first
			{ID: 21, Name: "Later", StartOn: "2027-02-10", Lines: []OrderLine{{10, 20}}},
			{ID: 20, Name: "Sooner", StartOn: "2027-01-10", Lines: []OrderLine{{10, 20}}},
		}
	})
	r := row(t, plan(t, b), "Cotton yarn") // each needs 5 kg: either one alone is covered
	if r.Buy != "4" || r.NeededBy != "2027-02-10" || r.OrderBy != "2027-02-03" {
		t.Errorf("buy %s by %s for %s; want 4 by 2027-02-03 for 2027-02-10", r.Buy, r.OrderBy, r.NeededBy)
	}
}

func TestLeadTimeFlags(t *testing.T) {
	for _, c := range []struct {
		lead *int
		want string
		left int
	}{{lead(18), "", 1}, {lead(19), "today", 0}, {lead(20), "late", -1}, {nil, "no-lead-time", 0}} {
		b := must(t, func(b *Book) { b.Materials[0].LeadDays = c.lead })
		p := plan(t, b)
		r := row(t, p, "Cotton yarn")
		if codes(r) != c.want || r.DaysLeft != c.left {
			t.Errorf("lead %v: flags %q, %d days left; want %q, %d", c.lead, codes(r), r.DaysLeft, c.want, c.left)
		}
		if c.want == "late" && (p.Level != "bad" || !strings.Contains(r.Flags[0].Text, "11 Jan 2027, 1 day after")) {
			t.Errorf("level %s, text %q", p.Level, r.Flags[0].Text)
		}
		if c.lead == nil && (r.OrderBy != "" || p.Buy[0].Material != r.Material || !strings.Contains(p.Headline, "no lead time")) {
			t.Errorf("an unknown lead time was not put first and said aloud: %+v", p)
		}
	}
}

func TestUncountedStockIsNotCalledZero(t *testing.T) {
	b := must(t, func(b *Book) { b.Materials[0].Stock, b.Materials[0].CountedOn = "", "" })
	p := plan(t, b)
	if r := row(t, p, "Cotton yarn"); codes(r) != "not-counted" || r.Buy != "9.1" || r.Stock != "" {
		t.Errorf("%+v", r)
	}
	if !strings.Contains(p.Headline, "1 was never counted") {
		t.Errorf("headline %q hides the missing count", p.Headline)
	}
}

func TestDeliveryAlreadyOrderedIsNotBoughtTwice(t *testing.T) {
	for _, c := range []struct{ name, on, day, buy, flags string }{
		{"in time", "7.1", "2027-01-10", "0", ""},
		{"part", "5", "2027-01-05", "2.1", ""},
		{"after work starts", "7.1", "2027-01-11", "0", "chase"},
		{"should have come already", "7.1", "2026-12-21", "0", "chase"},
	} {
		b := must(t, func(b *Book) { b.Materials[0].OnOrder, b.Materials[0].ExpectedOn = c.on, c.day })
		p := plan(t, b)
		r := row(t, p, "Cotton yarn")
		if r.Buy != c.buy || codes(r) != c.flags {
			t.Errorf("%s: buy %s flags %q; want %s %q", c.name, r.Buy, codes(r), c.buy, c.flags)
		}
		if c.flags == "chase" && p.Level != "bad" {
			t.Errorf("%s: level %s", c.name, p.Level)
		}
	}
	// A late delivery that the shelf does not need raises no alarm.
	b := must(t, func(b *Book) {
		b.Materials[0].Stock, b.Materials[0].OnOrder, b.Materials[0].ExpectedOn = "50", "5", "2027-03-01"
	})
	if r := row(t, plan(t, b), "Cotton yarn"); codes(r) != "" || r.Buy != "0" {
		t.Errorf("%+v", r)
	}
}

func TestNoOrdersIsNotAllClear(t *testing.T) {
	p := plan(t, must(t, func(b *Book) { b.Orders = nil }))
	if p.Level != "empty" || !strings.Contains(p.Headline, "nothing has been planned") {
		t.Errorf("%s %q", p.Level, p.Headline)
	}
}

func TestRefusesWhatItCannotRead(t *testing.T) {
	for name, c := range map[string]struct {
		change func(b *Book)
		want   string
	}{
		"comma":              {func(b *Book) { b.Designs[0].Lines[0].Qty = "1,500" }, "comma"},
		"negative":           {func(b *Book) { b.Materials[0].Stock = "-1" }, "plain number"},
		"half a clasp":       {func(b *Book) { b.Materials[1].Stock = "2.5" }, "whole number"},
		"zero quantity":      {func(b *Book) { b.Designs[0].Lines[0].Qty = "0" }, "quantity is 0"},
		"blank waste":        {func(b *Book) { b.Designs[0].Lines[0].Waste = "" }, "extra for waste"},
		"wrong unit kind":    {func(b *Book) { b.Designs[0].Lines[0].Unit = "m" }, "kept in kg"},
		"unknown unit":       {func(b *Book) { b.Designs[0].Lines[0].Unit = "hank" }, "not a unit"},
		"no unit":            {func(b *Book) { b.Materials[0].Unit = "" }, "not a unit"},
		"empty design":       {func(b *Book) { b.Designs[0].Lines = nil }, "at least one material"},
		"no material chosen": {func(b *Book) { b.Designs[0].Lines[0].MaterialID = 0 }, "choose a material"},
		"material twice": {func(b *Book) {
			b.Designs[0].Lines = append(b.Designs[0].Lines, b.Designs[0].Lines[0])
		}, "listed twice"},
		"design twice": {func(b *Book) { b.Orders[0].Lines[1].DesignID = 10 }, "listed twice"},
		"no design":    {func(b *Book) { b.Orders[0].Lines[0].DesignID = 99 }, "choose a design"},
		"no pieces":    {func(b *Book) { b.Orders[0].Lines[0].Pieces = 0 }, "pieces must be"},
		"no start day": {func(b *Book) { b.Orders[0].StartOn = "" }, "which day work starts"},
		"makes zero":   {func(b *Book) { b.Designs[0].Makes = 0 }, "must be from 1"},
		"same name, other spelling": {func(b *Book) {
			b.Materials[1].Name = "  cotton   YARN"
		}, "already on the material list"},
		"count without a day":    {func(b *Book) { b.Materials[0].CountedOn = "" }, "day the stock was counted"},
		"delivery without a day": {func(b *Book) { b.Materials[0].OnOrder = "5" }, "delivery is expected"},
		"negative lead":          {func(b *Book) { b.Materials[0].LeadDays = lead(-1) }, "lead time"},
	} {
		b := must(t, nil)
		c.change(b)
		if err := b.Validate(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want something about %q", name, err, c.want)
		}
		if _, err := b.Plan(today); err == nil {
			t.Errorf("%s: planned anyway", name)
		}
	}
}

// One material typed two ways would split its demand and net each half against
// its own stock, so the list could say "covered" for both.
func TestLookAlikeNamesAreRefused(t *testing.T) {
	for _, c := range []struct{ first, second string }{
		{"4mm wood beads", "4 mm Wood-Beads"}, {"Silk yarn", "silk.yarn"}, {"Fair, Jan", "fair jan"},
	} {
		b := must(t, nil)
		b.Materials[1].Name = c.first
		b.Materials = append(b.Materials, Material{ID: 3, Name: c.second, Unit: "pcs"})
		err := b.Validate()
		if err == nil || !strings.Contains(err.Error(), "already on the material list") || !strings.Contains(err.Error(), c.first) {
			t.Errorf("%q beside %q: %v", c.second, c.first, err)
		}
	}
	b := must(t, nil)
	b.Orders = append(b.Orders, Order{ID: 21, Name: "FAIR!", StartOn: "2027-01-10", Lines: []OrderLine{{10, 1}}})
	if err := b.Validate(); err == nil || !strings.Contains(err.Error(), "already on the order list") {
		t.Errorf("an order entered twice would double its demand: %v", err)
	}
	b = must(t, nil)
	b.Materials[1].Name = "--"
	if err := b.Validate(); err == nil || !strings.Contains(err.Error(), "letter or a number") {
		t.Errorf("a name with nothing to compare by: %v", err)
	}
}

func TestChangesKeepTheBookSound(t *testing.T) {
	b := must(t, nil)
	m := b.Materials[0]
	m.Unit = "g"
	if _, err := b.PutMaterial(m, today); err == nil {
		t.Error("changed 2 kg of stock into 2 g")
	}
	m = b.Materials[0]
	m.CountedOn = "2026-12-23"
	if _, err := b.PutMaterial(m, today); err == nil {
		t.Error("took a count from tomorrow")
	}
	if b.DeleteMaterial(1) == nil || b.DeleteDesign(10) == nil {
		t.Error("deleted something still in use, which would drop its demand silently")
	}
	o, err := b.PutOrder(Order{Name: " Second ", StartOn: "2027-01-02", Lines: []OrderLine{{10, 1}}})
	if err != nil || o.ID != 100 || o.Name != "Second" || b.NextID != 101 {
		t.Errorf("%+v %v", o, err)
	}
	if err := b.DeleteOrder(100); err != nil {
		t.Error(err)
	}
	if err := b.DeleteOrder(100); err == nil {
		t.Error("deleted an order that is not there")
	}
	if _, err := b.PutOrder(o); err == nil {
		t.Error("saved over an order that was deleted")
	}
}

func TestCSVCarriesFlagsAndIsSafeToOpen(t *testing.T) {
	b := must(t, func(b *Book) {
		b.Materials[0].Name, b.Materials[0].LeadDays = "=HYPERLINK(1)", nil
		b.Materials[1].OnOrder, b.Materials[1].ExpectedOn = "19", "2026-12-01"
	})
	var buf bytes.Buffer
	if err := plan(t, b).WriteCSV(&buf); err != nil {
		t.Fatal(err)
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(buf.String(), "\ufeff")))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if rows[1][0] != "'=HYPERLINK(1)" || rows[1][1] != "7.1" || rows[1][5] != "not set" || !strings.Contains(rows[1][11], "No lead time") {
		t.Errorf("%q", rows[1])
	}
	if rows[2][0] != "Clasp" || rows[2][1] != "0" || !strings.Contains(rows[2][11], "Chase it") {
		t.Errorf("a delivery to chase is missing from the file: %q", rows[2])
	}
}
