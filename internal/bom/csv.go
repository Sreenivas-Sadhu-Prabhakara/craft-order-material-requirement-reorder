package bom

import (
	"encoding/csv"
	"io"
	"slices"
	"strconv"
	"strings"
)

// WriteCSV writes the purchase list. Each row carries its own flags, so a list
// forwarded without the page still says what is wrong with it. A material with
// nothing to buy is left out unless it carries a flag, such as a late delivery.
func (p Plan) WriteCSV(w io.Writer) error {
	// The byte-order mark makes Excel read names in Hindi or Bangla correctly.
	if _, err := io.WriteString(w, "\ufeff"); err != nil {
		return err
	}
	out := csv.NewWriter(w)
	rows := [][]string{{"Material", "Buy", "Unit", "Order by", "Needed by", "Lead time (days)",
		"Total needed", "In stock", "Stock counted on", "Already ordered", "Delivery expected", "Flags"}}
	for _, r := range slices.Concat(p.Buy, p.Covered) {
		if r.Buy == "0" && len(r.Flags) == 0 {
			continue
		}
		lead, stock := "not set", r.Stock
		if r.LeadDays != nil {
			lead = strconv.Itoa(*r.LeadDays)
		}
		if stock == "" {
			stock = "not counted"
		}
		flags := []string{}
		for _, f := range r.Flags {
			flags = append(flags, f.Text)
		}
		rows = append(rows, []string{plain(r.Material), r.Buy, r.Unit, r.OrderBy, r.NeededBy, lead,
			r.Needed, stock, r.CountedOn, r.OnOrder, r.Expected, plain(strings.Join(flags, " "))})
	}
	rows = append(rows, []string{}, []string{"Made on", p.Today}, []string{"Orders covered", plain(strings.Join(p.Orders, "; "))},
		[]string{"Summary", p.Headline})
	if err := out.WriteAll(rows); err != nil {
		return err
	}
	return out.Error()
}

// plain stops a spreadsheet from running a typed name as a formula.
func plain(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
