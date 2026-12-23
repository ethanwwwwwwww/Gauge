package usage

import (
	"encoding/json"
	"math"
	"os"
	"testing"
	"time"
)

func TestPricing(t *testing.T) {
	data, err := os.ReadFile("testdata/costs.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		UsageRecord
		Time int64
		USD  *float64
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		c.Date = time.Unix(c.Time, 0)
		cost, ok := c.Cost()
		if c.USD == nil {
			if ok {
				t.Errorf("%s should be unpriced", c.Model)
			}
		} else if !ok || math.Abs(cost-*c.USD) > 1e-10 {
			t.Errorf("%s: got %v (priced=%v), want %v", c.Model, cost, ok, *c.USD)
		}
	}
}

func TestCatalog(t *testing.T) {
	for name, p := range pricingTable {
		if p.Input <= 0 || p.Output <= 0 || p.Read <= 0 || (p.Threshold != 0 && (p.LongInputFactor <= 0 || p.LongOutputFactor <= 0)) {
			t.Errorf("incomplete price for %s", name)
		}
	}
}
