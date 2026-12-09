package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pricingAutoSyncTestSource(name string, fields map[string]any) pricingAutoSyncSource {
	return pricingAutoSyncSource{Name: name, Data: effectivePricingSyncData(fields)}
}

func pricingAutoSyncTestLocal(fields map[string]any) map[string]any {
	return effectivePricingSyncData(fields)
}

func TestNormalizePricingModelName(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"bigmodel/GLM-5.3", "glm-5-3"},
		{"Deepseek-v4.1-flash", "deepseek-v4-1-flash"},
		{"anthropic/claude-opus-4-5", "claude-opus-4-5"},
		// A free tier keeps its suffix, the same rule as the deepseek case below.
		{"z-ai/glm-5.3-free", "glm-5-3-free"},
		{"cn:gpt-4o", "gpt-4o"},
		{"us:openai/gpt-4o", "gpt-4o"},
		{"openai/gpt-4o-latest", "gpt-4o"},
		{"openai/gpt-4o-20260101", "gpt-4o"},
		{"openai/gpt-4o-261017", "gpt-4o"},
		{"deepseek-v4.1-flash-1017", "deepseek-v4-1-flash-1017"},
		{"Some_Model.Name", "some-model-name"},
		{"  OpenAI/GPT-4O  ", "gpt-4o"},
		// A free tier must not collapse into the paid name; otherwise a free
		// model inherits the paid price on the next sync.
		{"deepseek-v4.1-flash-free", "deepseek-v4-1-flash-free"},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			assert.Equal(t, tc.want, normalizePricingModelName(tc.in))
		})
	}
}

func TestPricingAutoSyncPlanPriorityAndNormalization(t *testing.T) {
	expression := `tier("base", p * 2 + c * 8)`
	cases := []struct {
		name           string
		local          map[string]any
		names          []string
		sources        []pricingAutoSyncSource
		wantSelections map[string]map[string]any
		wantByName     int
		wantNormalized int
		wantUnmatched  []string
	}{
		{
			name:  "channel wins over models.dev",
			local: pricingAutoSyncTestLocal(map[string]any{"model_ratio": map[string]float64{"m": 1}}),
			names: []string{"m"},
			sources: []pricingAutoSyncSource{
				pricingAutoSyncTestSource("Channel(1)", map[string]any{"model_ratio": map[string]float64{"m": 2}}),
				pricingAutoSyncTestSource("models.dev", map[string]any{"model_ratio": map[string]float64{"m": 3}}),
			},
			wantSelections: map[string]map[string]any{"m": {"ModelRatio": float64(2)}},
			wantByName:     1,
		},
		{
			name:  "field falls through when the first source lacks it",
			local: pricingAutoSyncTestLocal(map[string]any{"model_ratio": map[string]float64{"m": 1}}),
			names: []string{"m"},
			sources: []pricingAutoSyncSource{
				pricingAutoSyncTestSource("Channel(1)", map[string]any{
					"model_ratio":      map[string]float64{"m": 1},
					"completion_ratio": map[string]float64{"m": 4},
				}),
				pricingAutoSyncTestSource("models.dev", map[string]any{
					"model_ratio":      map[string]float64{"m": 3},
					"completion_ratio": map[string]float64{"m": 9},
				}),
			},
			wantSelections: map[string]map[string]any{"m": {"CompletionRatio": float64(4)}},
			wantByName:     1,
		},
		{
			name:  "equal values are not applied",
			local: pricingAutoSyncTestLocal(map[string]any{"model_ratio": map[string]float64{"m": 1}}),
			names: []string{"m"},
			sources: []pricingAutoSyncSource{
				pricingAutoSyncTestSource("Channel(1)", map[string]any{"model_ratio": map[string]float64{"m": 1}}),
			},
			wantSelections: map[string]map[string]any{},
			wantByName:     1,
		},
		{
			name:  "normalized name matches while local name is kept",
			local: pricingAutoSyncTestLocal(map[string]any{"model_ratio": map[string]float64{"bigmodel/GLM-5.3": 1}}),
			names: []string{"bigmodel/GLM-5.3"},
			sources: []pricingAutoSyncSource{
				pricingAutoSyncTestSource("models.dev", map[string]any{"model_ratio": map[string]float64{"glm-5-3": 2}}),
			},
			wantSelections: map[string]map[string]any{"bigmodel/GLM-5.3": {"ModelRatio": float64(2)}},
			wantNormalized: 1,
		},
		{
			name:  "no source is reported unmatched",
			local: pricingAutoSyncTestLocal(map[string]any{"model_ratio": map[string]float64{"private-model": 2}}),
			names: []string{"private-model"},
			sources: []pricingAutoSyncSource{
				pricingAutoSyncTestSource("models.dev", map[string]any{"model_ratio": map[string]float64{"other": 2}}),
			},
			wantSelections: map[string]map[string]any{},
			wantUnmatched:  []string{"private-model"},
		},
		{
			name:  "expression source supersedes lower priority ratios",
			local: pricingAutoSyncTestLocal(map[string]any{"model_ratio": map[string]float64{"m": 1}}),
			names: []string{"m"},
			sources: []pricingAutoSyncSource{
				pricingAutoSyncTestSource("Channel(1)", map[string]any{
					billing_setting.BillingModeField: map[string]string{"m": billing_setting.BillingModeTieredExpr},
					billing_setting.BillingExprField: map[string]string{"m": expression},
				}),
				pricingAutoSyncTestSource("models.dev", map[string]any{"model_ratio": map[string]float64{"m": 2}}),
			},
			wantSelections: map[string]map[string]any{"m": {
				"billing_setting.billing_mode": billing_setting.BillingModeTieredExpr,
				"billing_setting.billing_expr": expression,
			}},
			wantByName: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := buildPricingAutoSyncPlan(tc.local, tc.names, tc.sources, false, nil)
			selections := make(map[string]map[string]any, len(plan.Selections))
			for _, selection := range plan.Selections {
				selections[selection.ModelName] = selection.Overrides
			}
			assert.Equal(t, tc.wantSelections, selections)
			assert.Equal(t, tc.wantByName, plan.MatchedByName)
			assert.Equal(t, tc.wantNormalized, plan.MatchedByNormalized)
			assert.ElementsMatch(t, tc.wantUnmatched, plan.Unmatched)
		})
	}
}

func TestPricingAutoSyncPlanAddModelsOnlyCoversLocalInventory(t *testing.T) {
	// The upstream catalog lists far more models than this site sells. Only the
	// local inventory that is missing from the catalog may be created; otherwise
	// a models.dev sync would import thousands of models nobody routes to.
	source := pricingAutoSyncTestSource("models.dev", map[string]any{
		"model_ratio": map[string]float64{
			"brand-new-model": 1,
			"catalog-model":   1,
		},
	})
	plan := buildPricingAutoSyncPlan(nil, []string{"mine", "catalog-model"}, []pricingAutoSyncSource{source}, true, map[string]bool{
		"catalog-model": true,
	})
	assert.Equal(t, []string{"mine"}, plan.ModelsToCreate)
}

func TestCreateMissingModelsIsIdempotent(t *testing.T) {
	db := modelManagementDB(t, "sqlite", "")
	created, err := model.CreateMissingModels([]string{"auto-sync-a", "auto-sync-b", "auto-sync-a"})
	require.NoError(t, err)
	assert.Equal(t, []string{"auto-sync-a", "auto-sync-b"}, created)

	created, err = model.CreateMissingModels([]string{"auto-sync-b", "auto-sync-c"})
	require.NoError(t, err)
	assert.Equal(t, []string{"auto-sync-c"}, created)

	var names []string
	require.NoError(t, db.Model(&model.Model{}).Where("model_name LIKE ?", "auto-sync-%").Pluck("model_name", &names).Error)
	assert.ElementsMatch(t, []string{"auto-sync-a", "auto-sync-b", "auto-sync-c"}, names)
}

func TestRunPricingAutoSyncDryRunAndFailureIsolation(t *testing.T) {
	db := modelManagementDB(t, "sqlite", "")
	require.NoError(t, model.UpdateModelPricing([]model.ModelPricingChange{{
		ModelName:       "alpha",
		ExpectedVersion: model.ModelPricingVersion(model.PricingValues{}),
		Pricing:         model.PricingValues{"ModelRatio": float64(1)},
	}}))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad/api/pricing" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":[{"model_name":"alpha","model_ratio":5,"completion_ratio":2}]}`))
	}))
	defer server.Close()

	badBase, goodBase := server.URL+"/bad", server.URL+"/good"
	require.NoError(t, db.Create(&model.Channel{Id: 1, Name: "Bad", Type: 1, Status: common.ChannelStatusEnabled, Key: "test", BaseURL: &badBase}).Error)
	require.NoError(t, db.Create(&model.Channel{Id: 2, Name: "Good", Type: 1, Status: common.ChannelStatusEnabled, Key: "test", BaseURL: &goodBase}).Error)

	common.OptionMapRWMutex.Lock()
	common.OptionMap[pricingAutoSyncEnabledOption] = "true"
	common.OptionMap[pricingAutoSyncIntervalHoursOption] = "24"
	common.OptionMap[pricingAutoSyncChannelIDsOption] = "[1,2]"
	common.OptionMap[pricingAutoSyncIncludePresetsOption] = "false"
	common.OptionMap[pricingAutoSyncAddModelsOption] = "false"
	common.OptionMapRWMutex.Unlock()

	var dryRunResponse struct {
		Success bool                  `json:"success"`
		Data    pricingAutoSyncResult `json:"data"`
	}
	recorder := modelManagementRequest(t, RunPricingAutoSync, http.MethodPost, "/api/ratio_sync/auto/run", map[string]any{"dry_run": true}, &dryRunResponse)
	require.True(t, dryRunResponse.Success, recorder.Body.String())
	assert.Equal(t, 1, dryRunResponse.Data.Applied)
	require.Len(t, dryRunResponse.Data.Errors, 1)
	assert.Equal(t, "Bad(1)", dryRunResponse.Data.Errors[0].Source)
	assert.Contains(t, dryRunResponse.Data.Errors[0].Error, "404")

	snapshot, err := model.GetModelPricingSnapshot([]string{"alpha"})
	require.NoError(t, err)
	assert.Equal(t, float64(1), snapshot.Entries[0].Configured["ModelRatio"], "dry run must not write pricing")

	var stateCount int64
	require.NoError(t, db.Model(&model.Option{}).Where("key = ?", pricingAutoSyncLastRunOption).Count(&stateCount).Error)
	assert.Zero(t, stateCount, "dry run must not write run state")

	var runResponse struct {
		Success bool                  `json:"success"`
		Data    pricingAutoSyncResult `json:"data"`
	}
	recorder = modelManagementRequest(t, RunPricingAutoSync, http.MethodPost, "/api/ratio_sync/auto/run", map[string]any{"dry_run": false}, &runResponse)
	require.True(t, runResponse.Success, recorder.Body.String())
	assert.Equal(t, 1, runResponse.Data.Applied)

	snapshot, err = model.GetModelPricingSnapshot([]string{"alpha"})
	require.NoError(t, err)
	assert.Equal(t, float64(5), snapshot.Entries[0].Configured["ModelRatio"])
	assert.Equal(t, float64(2), snapshot.Entries[0].Configured["CompletionRatio"])
	require.NoError(t, db.Model(&model.Option{}).Where("key = ?", pricingAutoSyncLastRunOption).Count(&stateCount).Error)
	assert.Equal(t, int64(1), stateCount)

	recorder = modelManagementRequest(t, RunPricingAutoSync, http.MethodPost, "/api/ratio_sync/auto/run", map[string]any{}, &runResponse)
	require.True(t, runResponse.Success, recorder.Body.String())
	assert.Equal(t, 0, runResponse.Data.Applied)
	assert.Greater(t, runResponse.Data.Unchanged, 0)
	assert.Contains(t, runResponse.Data.Errors[0].Error, "404")
}

func TestPricingAutoSyncRunRejectsConcurrentRun(t *testing.T) {
	pricingAutoSyncRunMu.Lock()
	defer pricingAutoSyncRunMu.Unlock()

	recorder := modelManagementRequest(t, RunPricingAutoSync, http.MethodPost, "/api/ratio_sync/auto/run", map[string]any{}, nil)
	assert.Equal(t, http.StatusConflict, recorder.Code)
}

func TestPricingAutoSyncDue(t *testing.T) {
	cfg := pricingAutoSyncConfig{Enabled: true, IntervalHours: 24}
	assert.True(t, pricingAutoSyncDue(100, cfg))
	cfg.LastRun = 100
	assert.False(t, pricingAutoSyncDue(100+24*3600-1, cfg))
	assert.True(t, pricingAutoSyncDue(100+24*3600, cfg))
	cfg.Enabled = false
	assert.False(t, pricingAutoSyncDue(100+48*3600, cfg))
}

func TestPricingAutoSyncPresetOnlyFillsGaps(t *testing.T) {
	local := pricingAutoSyncTestLocal(map[string]any{
		"model_ratio":      map[string]float64{"priced": 1},
		"completion_ratio": map[string]float64{"priced": 4},
	})
	sources := []pricingAutoSyncSource{
		{Name: "models.dev 价格预设", Preset: true, Data: effectivePricingSyncData(map[string]any{
			"model_ratio":      map[string]float64{"priced": 9, "gap": 2},
			"completion_ratio": map[string]float64{"priced": 9, "gap": 3},
		})},
	}
	plan := buildPricingAutoSyncPlan(local, []string{"gap", "priced"}, sources, false, nil)

	// The operator already priced "priced"; a built-in baseline must not
	// overwrite a deliberate markup. Only the model without a price is filled.
	require.Len(t, plan.Selections, 1)
	assert.Equal(t, "gap", plan.Selections[0].ModelName)
	assert.Equal(t, float64(2), plan.Selections[0].Overrides["ModelRatio"])
	assert.Equal(t, float64(3), plan.Selections[0].Overrides["CompletionRatio"])
}
