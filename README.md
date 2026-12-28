# Craft Order Material-Requirement & Reorder Planner

Works out the total materials a set of craft orders needs, takes off the stock on hand, and lists what to buy and by when. Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/), free open-source tools for small businesses in India and the Philippines (MSME-686).

## What it does

- **Bill of materials per design.** Each design lists its materials, with a quantity, a unit and an extra for waste.
- **Total demand.** It multiplies every design by the pieces ordered and adds the results across all orders.
- **Net of stock.** It takes off what is on the shelf and what is already ordered. All orders share one shelf, and the order whose work starts first draws first.
- **One purchase list.** Each material shows the quantity to buy, the last day to order it, and which orders need it. Print it or download it as CSV.
- **Flags.** Too late to arrive, must be ordered today, no lead time set, stock never counted, and a delivery that is overdue or comes after work starts.

## Who it's for

Craft units and cooperatives that take production orders for several designs at once and buy yarn, beads, clay, wood, findings or dyes from a limited budget.

## The rules it implements

No law applies to this calculation, and the tool quotes none. The only outside figures are unit conversions, which are exact by definition:

| Figure | Value | Source (page date) |
| --- | --- | --- |
| Inch, foot, yard | 2.54 cm, 30.48 cm, 91.44 cm | [NIST SP 811, Appendix B.8](https://www.nist.gov/pml/special-publication-811/nist-guide-si-appendix-b-conversion-factors/nist-guide-si-appendix-b8) (18 August 2025) |
| Square foot | 929.0304 sq cm | same page |
| Pound | 453.59237 g | [NIST SP 811, footnote 22](https://www.nist.gov/pml/special-publication-811/nist-guide-si-footnotes) (18 August 2025) |
| Ounce | 28.349523125 g, one sixteenth of a pound | worked out from the pound |

The planning rules are this tool's own:

| Rule | How it works |
| --- | --- |
| Need for one order line | quantity × (1 + waste %) × pieces ÷ pieces the list makes |
| Waste | Added on top: 10% turns 100 g into 110 g. It is not 100 ÷ 0.9. |
| Buy | total need − stock − already ordered, never below 0 |
| Rounding | Once, on the total, always up: to a whole piece, or to 0.001 of any other unit |
| Order by | the day work starts on the first order that runs short − lead time in calendar days |
| Names | Two materials, designs or orders whose names differ only in case, spaces or punctuation ("4mm beads" and "4 mm Beads") are refused as the same one, so one material's demand is never split in two. |
| Already ordered | Always taken off the quantity to buy, so nothing is bought twice. If it is overdue, or comes after work starts on an order that needs it, the row is flagged. Changing the shelf count while a delivery is still listed asks first, so a delivery already on the shelf is not counted twice. |

Quantities are exact fractions throughout. There is no floating-point arithmetic.

## Install and run

You need Go 1.25 or later. There are no other dependencies.

```sh
go build .
./craft-order-material-requirement-reorder
```

Then open <http://127.0.0.1:8080>. Run the tests with `go test ./...`.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on. Only this computer can reach the default. |
| `-data` | `./craft-order-material-requirement-reorder-data.json` | The data file. |

Start with **Materials and stock**, then **Designs**, then **Orders**. The [explainer page](https://sreenivas-sadhu-prabhakara.github.io/craft-order-material-requirement-reorder/) has a worked example.

## Your data

Everything is in the one JSON file named by `-data`. Copy it to back it up. On macOS and Linux only your own user account (and an administrator) can read it. The tool makes no outbound connection. If the file is damaged, the tool refuses to start and leaves the file alone.

## Scope and accuracy

What it does not do:

- **It cannot see what you left out.** A material missing from a design is missing from the list. An old stock count gives a wrong list; the count date is shown on every row.
- **It does not know pack sizes, minimum orders or prices.** Round up to what your supplier sells.
- **Lead times are calendar days that you type in.** It does not know holidays or supplier delays.
- **It does not take stock off as work goes on.** Lower "pieces still to make" and recount the shelf together. If you do only one, the list is wrong.
- **One start date per order, and one expected delivery per material.** With several deliveries coming, enter the total and the last date.
- **A material keeps one unit for good.** It converts weight to weight and length to length. It does not turn metres of yarn into grams, and it has no cubic measure for timber.
- **It keeps no history.** Editing replaces the old figure. It is a planner, not a stock register.
- **One computer.** It does not sync, and it has no login.

MIT licensed.
