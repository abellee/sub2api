package effects

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCreditRandomBoundsAndTailTermination(t *testing.T) {
	c := CreditConfig{Credit: "1", MinPercent: 50, ExhaustPercent: 10}
	for range 1000 {
		n, err := Deduct(c, 100000000, 100000000, 20000000)
		require.NoError(t, err)
		require.GreaterOrEqual(t, n, int64(10000000))
		require.LessOrEqual(t, n, int64(20000000))
		remaining := int64(100000000)
		uses := 0
		for remaining > 0 && uses < 10 {
			d, err := Deduct(c, 100000000, remaining, 100000000)
			require.NoError(t, err)
			require.LessOrEqual(t, d, remaining)
			remaining -= d
			uses++
		}
		require.Zero(t, remaining)
		require.LessOrEqual(t, uses, 5)
	}
	n, err := Deduct(c, 100000000, 10000000, 3000000)
	require.NoError(t, err)
	require.Equal(t, int64(3000000), n)
	n, err = Deduct(c, 100000000, 1, 1)
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
}
func TestCreditConfigMoneyPrecision(t *testing.T) {
	for _, v := range []string{"0", "-1", "NaN", "1e2", "1000001", "0.000000001"} {
		require.Error(t, (CreditConfig{Credit: v, MinPercent: 50, ExhaustPercent: 10}).Validate(), v)
	}
	for _, c := range []CreditConfig{{"1", 0, 10}, {"1", 101, 10}, {"1", 50, 0}, {"1", 50, 101}} {
		require.Error(t, c.Validate())
	}
	n, err := Units("0.12345678910000000457")
	require.NoError(t, err)
	require.Equal(t, int64(12345678), n)
	require.Equal(t, "0.12345678", Money(n))
	require.NoError(t, (CreditConfig{"0.00000001", 1, 1}).Validate())
}
