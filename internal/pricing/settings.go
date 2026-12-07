package pricing

import (
	"fmt"
	"time"
)

const (
	DefaultCostMultiplier = "1"
	fullPrice             = 1000
)

type Settings struct {
	Overrides      map[string]Override `json:"overrides"`
	CostMultiplier string              `json:"cost_multiplier"`
}

func parseCostMultiplier(value string) (int64, error) {
	units, err := parseUSDPerMillion(value)
	if err != nil || units > fullPrice {
		return 0, fmt.Errorf("cost_multiplier 必须在 0 到 1 之间，最多三位小数")
	}
	return units, nil
}

func ValidateCostMultiplier(value string) error {
	_, err := parseCostMultiplier(value)
	return err
}

func (s Settings) NewBuilder(basis string, location *time.Location) (*Builder, error) {
	multiplier, err := parseCostMultiplier(s.CostMultiplier)
	if err != nil {
		return nil, err
	}
	b, err := NewBuilderForBasis(s.Overrides, basis, location)
	if err != nil {
		return nil, err
	}
	b.costMultiplier = multiplier
	return b, nil
}

func discountedUSD(nano, multiplier int64) string {
	// Scale after aggregation and round to the nearest nano-USD. Split
	// before multiplying so large, valid totals cannot overflow.
	whole := (nano / fullPrice) * multiplier
	fraction := (nano%fullPrice*multiplier + fullPrice/2) / fullPrice
	return formatNanoUSD(whole + fraction)
}
