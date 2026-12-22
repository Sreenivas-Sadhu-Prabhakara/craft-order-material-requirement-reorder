// Package bom works out what materials a set of craft orders needs, what is
// missing from the shelf, and by when the missing part has to be ordered.
//
// Every quantity is an exact fraction (math/big.Rat) from the moment it is read
// until it is printed. There is no floating point anywhere in the package.
package bom

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

// Unit is one unit of measure. Two units convert only when they share a Kind.
type Unit struct {
	Code string `json:"code"`
	Kind string `json:"kind"`
	size *big.Rat
}

// Units is every unit the tool knows. Sizes are in g, cm, sq cm, ml and pieces.
// The inch, foot, yard, square foot and pound factors are exact by definition:
// NIST SP 811 Appendix B.8 and its footnote 22. See the README's rules table.
var Units = []Unit{
	{"g", "weight", rat("1")},
	{"kg", "weight", rat("1000")},
	{"oz", "weight", rat("28.349523125")},
	{"lb", "weight", rat("453.59237")},
	{"cm", "length", rat("1")},
	{"m", "length", rat("100")},
	{"inch", "length", rat("2.54")},
	{"ft", "length", rat("30.48")},
	{"yard", "length", rat("91.44")},
	{"sq m", "area", rat("10000")},
	{"sq ft", "area", rat("929.0304")},
	{"ml", "volume", rat("1")},
	{"litre", "volume", rat("1000")},
	{"pcs", "count", rat("1")},
}

func rat(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		panic("bad number in the unit table: " + s)
	}
	return r
}

func findUnit(code string) (Unit, error) {
	for _, u := range Units {
		if u.Code == code {
			return u, nil
		}
	}
	return Unit{}, fmt.Errorf("%q is not a unit this tool knows", code)
}

// convert restates a quantity in another unit of the same kind.
func convert(q *big.Rat, from, to string) (*big.Rat, error) {
	f, err := findUnit(from)
	if err != nil {
		return nil, err
	}
	t, err := findUnit(to)
	if err != nil {
		return nil, err
	}
	if f.Kind != t.Kind {
		return nil, fmt.Errorf("%s is a %s and %s is a %s, so one cannot be turned into the other", from, f.Kind, to, t.Kind)
	}
	out := new(big.Rat).Mul(q, f.size)
	return out.Quo(out, t.size), nil
}

var plainNumber = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,6})?$`)

// parseQty reads a plain decimal. A comma is refused, not guessed at: 1,500 is
// fifteen hundred to one reader and one and a half to another.
func parseQty(s string, places int) (*big.Rat, error) {
	if strings.Contains(s, ",") {
		return nil, fmt.Errorf("%q has a comma: write 1500 or 1.5", s)
	}
	if !plainNumber.MatchString(s) {
		return nil, fmt.Errorf("%q is not a plain number such as 12 or 2.5", s)
	}
	if _, frac, _ := strings.Cut(s, "."); len(frac) > places {
		if places == 0 {
			return nil, fmt.Errorf("%q must be a whole number", s)
		}
		return nil, fmt.Errorf("%q has more than %d decimal places", s, places)
	}
	return rat(s), nil
}

// stockPlaces is how finely a quantity in this unit is counted and bought:
// whole pieces, otherwise a thousandth (1 g of a kg, 1 mm of a metre).
func stockPlaces(unit string) int {
	if u, err := findUnit(unit); err == nil && u.Kind == "count" {
		return 0
	}
	return 3
}

// show prints a quantity in its unit, rounded up to that unit's finest step and
// never down: a list that rounds down buys too little.
func show(q *big.Rat, unit string) string {
	places := stockPlaces(unit)
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil)
	n := new(big.Int).Mul(q.Num(), scale)
	n.Add(n, new(big.Int).Sub(q.Denom(), big.NewInt(1)))
	n.Quo(n, q.Denom())
	s := new(big.Rat).SetFrac(n, scale).FloatString(places)
	if places > 0 {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}
