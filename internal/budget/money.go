package budget

// Money is an amount in billionths of a US dollar. A price of $0.10 per million
// tokens is exactly 100 per token, so sums have no rounding errors.
type Money int64

// USD is one US dollar.
const USD Money = 1_000_000_000

// Price is per token. Known is false if nobody told CullSnap the price.
type Price struct {
	Input, Output Money
	// MaxInput is the most input tokens per request for which the price holds,
	// 0 for any: some models cost more for long requests.
	MaxInput int64
	// SurchargePercent is added to the cost: what a provider may bill above its
	// listed price, so that a hold never stays below the bill.
	SurchargePercent int
	Known            bool
}

// Amount is what one request uses.
type Amount struct {
	InputTokens, OutputTokens int64
	Cost                      Money
}

// maxAmount bounds every count and cost of one request: about a million
// dollars. What a server claims can be anything, and sums of bounded values do
// not overflow.
const maxAmount = 1 << 50

// Of is what a request with that many tokens costs. The cost is 0 if the price
// is not known. Negative values count as 0.
func (p Price) Of(input, output int64) Amount {
	a := Amount{InputTokens: bounded(input), OutputTokens: bounded(output)}
	if p.Known {
		listed := bounded(times(a.InputTokens, int64(p.Input)) + times(a.OutputTokens, int64(p.Output)))
		extra := int64(max(p.SurchargePercent, 0))
		// Rounded up: a hold may be a little high, never low.
		a.Cost = Money(bounded(listed + (times(listed, extra)+99)/100))
	}
	return a
}

// bounded keeps n between 0 and maxAmount.
func bounded(n int64) int64 {
	return min(max(n, 0), maxAmount)
}

// times multiplies a count by a price per token, at most maxAmount.
func times(count, price int64) int64 {
	if count <= 0 || price <= 0 {
		return 0
	}
	if count > maxAmount/price {
		return maxAmount
	}
	return count * price
}

// bounded keeps every part of a between 0 and maxAmount.
func (a Amount) bounded() Amount {
	return Amount{
		InputTokens:  bounded(a.InputTokens),
		OutputTokens: bounded(a.OutputTokens),
		Cost:         Money(bounded(int64(a.Cost))),
	}
}

func (a Amount) plus(b Amount) Amount {
	return Amount{
		InputTokens:  a.InputTokens + b.InputTokens,
		OutputTokens: a.OutputTokens + b.OutputTokens,
		Cost:         a.Cost + b.Cost,
	}
}

func (a Amount) minus(b Amount) Amount {
	return Amount{
		InputTokens:  a.InputTokens - b.InputTokens,
		OutputTokens: a.OutputTokens - b.OutputTokens,
		Cost:         a.Cost - b.Cost,
	}
}
