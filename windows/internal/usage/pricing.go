package usage

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"
)

// USD per million tokens. A missing write rate means ordinary input pricing.
type Pricing struct {
	Input, Output, Read               float64
	WriteShort, WriteLong             float64
	Threshold                         int
	LongInputFactor, LongOutputFactor float64
	DoubleFrom, WritePremiumFrom      int64
}

//go:embed pricing.json
var pricingData []byte

var pricingTable map[string]Pricing

func init() {
	if err := json.Unmarshal(pricingData, &pricingTable); err != nil {
		panic(err)
	}
}

var deploymentSuffix = regexp.MustCompile(`-([0-9]{4}-?[0-9]{2}-?[0-9]{2}|[0-9]{3})$`)

func lookupPrice(model string) (Pricing, bool) {
	key := strings.ToLower(strings.TrimSpace(model))
	key = strings.TrimSuffix(key[strings.LastIndex(key, "/")+1:], "[1m]")
	if strings.HasPrefix(key, "claude-") {
		key = strings.ReplaceAll(key, ".", "-")
	}
	if p, ok := pricingTable[key]; ok {
		return p, true
	}
	for _, suffix := range []string{"-preview-customtools", "-preview", "-latest", "-thinking", "-none", "-low", "-medium", "-high", "-xhigh", "-max"} {
		if strings.HasSuffix(key, suffix) {
			key = strings.TrimSuffix(key, suffix)
			break
		}
	}
	key = strings.TrimSuffix(deploymentSuffix.ReplaceAllString(key, ""), "-preview")
	p, ok := pricingTable[key]
	return p, ok
}

func (r UsageRecord) Cost() (float64, bool) {
	p, ok := lookupPrice(r.Model)
	if !ok {
		return 0, false
	}
	if p.WriteShort == 0 {
		p.WriteShort = p.Input
	}
	if p.WritePremiumFrom != 0 && r.Date.Unix() >= p.WritePremiumFrom {
		p.WriteShort = 1.25 * p.Input
	}
	if p.WriteLong == 0 {
		p.WriteLong = p.WriteShort
	}
	inputCost := float64(r.Input)*p.Input + float64(r.Read)*p.Read +
		float64(r.Write5m)*p.WriteShort + float64(r.Write1h)*p.WriteLong
	outputCost := float64(r.Output) * p.Output
	if p.Threshold > 0 && r.Input+r.Read+r.Write5m+r.Write1h > p.Threshold {
		inputCost *= p.LongInputFactor
		outputCost *= p.LongOutputFactor
	}
	sum := inputCost + outputCost
	if p.DoubleFrom != 0 && r.Date.Unix() >= p.DoubleFrom {
		sum *= 2
	}
	return sum / 1e6, true
}
