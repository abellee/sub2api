package lottery

import "testing"

func TestEmberPrize(t *testing.T) {
	p := Prize{Name: "余额", PrizeType: PrizeEmberBalance, Stock: 1, Value: 1.23}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	p.Value = 0.001
	if p.Validate() == nil {
		t.Fatal("fractional cents accepted")
	}
	p.PrizeType = PrizeBalance
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
}
