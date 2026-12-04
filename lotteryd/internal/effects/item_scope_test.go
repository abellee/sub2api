package effects

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestItemScopeMultiSelectMatchesAnyWithinAndAllAcrossDimensions(t *testing.T) {
	s := ItemUsageScope{Models: []string{"neon", "flash"}, RequestTypes: []string{"stream", "ws_v2"}, BillingModes: []string{"token", "image"}, GroupIDs: []int64{174, 175}}
	require.NoError(t, s.Validate())
	data := map[string]string{"model": "flash", "request_type": "ws_v2", "billing_mode": "image", "group_id": "175"}
	require.True(t, s.Matches(data))
	for _, field := range []string{"model", "request_type", "billing_mode", "group_id"} {
		original := data[field]
		data[field] = "not-allowed"
		require.False(t, s.Matches(data), field)
		delete(data, field)
		require.False(t, s.Matches(data), field)
		data[field] = original
	}
	require.True(t, (ItemUsageScope{}).Matches(nil))
}

func TestItemScopeRejectsUnknownEnumsDuplicateValuesAndInvalidGroups(t *testing.T) {
	for _, s := range []ItemUsageScope{
		{Models: []string{""}}, {Models: []string{"model", "model"}}, {RequestTypes: []string{"responses"}},
		{BillingModes: []string{"unknown"}}, {GroupIDs: []int64{0}}, {GroupIDs: []int64{2, 2}},
	} {
		require.Error(t, s.Validate(), "%+v", s)
	}
}
