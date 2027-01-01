package llm

import (
	"bytes"
	"cullsnap/internal/budget"
	"cullsnap/internal/logger"
	_ "embed"
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"sync"
)

const (
	tokensPerMillion = 1_000_000
	maxMoney         = 1 << 50 // as in budget: about a million dollars
	maxDecimal       = 40
)

// A short exponent only: a huge one would take all memory to work out.
var decimal = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?([eE][-+]?[0-9]{1,2})?$`)

// ParseDollars reads an amount of dollars written as a decimal, rounded up to
// the next billionth. A negative amount and anything else is not ok.
func ParseDollars(s string) (budget.Money, bool) { return money(s, int64(budget.USD)) }

// perToken reads a price in dollars per million tokens.
func perToken(s string) (budget.Money, bool) { return money(s, int64(budget.USD)/tokensPerMillion) }

func money(s string, factor int64) (budget.Money, bool) {
	if len(s) > maxDecimal || !decimal.MatchString(s) {
		return 0, false
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return 0, false
	}
	r.Mul(r, new(big.Rat).SetInt64(factor))
	n, rest := new(big.Int).QuoRem(r.Num(), r.Denom(), new(big.Int))
	if rest.Sign() != 0 {
		n.Add(n, big.NewInt(1))
	}
	if !n.IsInt64() || n.Int64() > maxMoney {
		return 0, false
	}
	return budget.Money(n.Int64()), true
}

//go:embed prices.json
var pricesJSON []byte

type priceTable struct {
	asOf   string
	models map[string]budget.Price // by "profile/model"
}

func parsePrices(data []byte) (priceTable, error) {
	var file struct {
		AsOf   string `json:"asOf"`
		Models map[string]struct {
			In       string `json:"in"`
			Out      string `json:"out"`
			MaxInput int64  `json:"maxInput"`
		} `json:"models"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return priceTable{}, fmt.Errorf("llm: bad prices: %w", err)
	}
	table := priceTable{asOf: file.AsOf, models: map[string]budget.Price{}}
	for name, m := range file.Models {
		in, inOK := perToken(m.In)
		out, outOK := perToken(m.Out)
		if !inOK || !outOK || m.MaxInput < 0 {
			return priceTable{}, fmt.Errorf("llm: bad price of %s", name)
		}
		table.models[name] = budget.Price{Input: in, Output: out, MaxInput: m.MaxInput, Known: true}
	}
	return table, nil
}

var loadPrices = sync.OnceValue(func() priceTable {
	table, err := parsePrices(pricesJSON)
	if err != nil && logger.Log != nil {
		logger.Log.Error("llm: no prices", "error", err)
	}
	return table
})

// PriceSource says where a price came from.
type PriceSource string

// The sources, in the order of trust after the endpoint itself.
const (
	PriceLocal   PriceSource = "local"   // on this computer or in the network: free
	PriceTyped   PriceSource = "typed"   // by the person
	PriceListed  PriceSource = "listed"  // the provider's model list
	PriceBundled PriceSource = "bundled" // prices.json
	PriceUnknown PriceSource = ""
)

// Price is a price with its source. Date is that of the bundled file.
type Price struct {
	budget.Price
	Source PriceSource
	Date   string
}

// BilledPrice is the price at which a use is counted: without the surcharge
// where the answer rules it out.
func (u Usage) BilledPrice(price budget.Price) budget.Price {
	if u.AtListPrice {
		price.SurchargePercent = 0
	}
	return price
}

// ResolvePrice picks the price of a model: nothing for a local endpoint, else
// what the person typed, what the provider's list said when the model was chosen,
// the bundled file, or unknown. typed and listed count only if Known.
func ResolvePrice(e Endpoint, model string, typed, listed budget.Price) Price {
	if e.Local() {
		return Price{Price: budget.Price{Known: true}, Source: PriceLocal}
	}
	price := resolvePaidPrice(e, model, typed, listed)
	if price.Known {
		price.SurchargePercent = e.Profile.SurchargePercent
	}
	return price
}

func resolvePaidPrice(e Endpoint, model string, typed, listed budget.Price) Price {
	switch {
	case typed.Known:
		return Price{Price: typed, Source: PriceTyped}
	case listed.Known:
		return Price{Price: listed, Source: PriceListed}
	}
	table := loadPrices()
	if p, ok := table.models[e.Profile.ID+"/"+model]; ok {
		return Price{Price: p, Source: PriceBundled, Date: table.asOf}
	}
	return Price{}
}
