package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"

	"github.com/gin-gonic/gin"
)

const (
	pricingAutoSyncEnabledOption        = "PricingAutoSyncEnabled"
	pricingAutoSyncIntervalHoursOption  = "PricingAutoSyncIntervalHours"
	pricingAutoSyncChannelIDsOption     = "PricingAutoSyncChannelIDs"
	pricingAutoSyncIncludePresetsOption = "PricingAutoSyncIncludePresets"
	pricingAutoSyncAddModelsOption      = "PricingAutoSyncAddModels"
	pricingAutoSyncLastRunOption        = "PricingAutoSyncLastRun"
	pricingAutoSyncLastResultOption     = "PricingAutoSyncLastResult"

	defaultPricingAutoSyncIntervalHours = 24
	minPricingAutoSyncIntervalHours     = 1
	maxPricingAutoSyncIntervalHours     = 168
	maxPricingAutoSyncUnmatched         = 50
)

// pricingSyncFieldOptionKeys maps the sync-facing field names to the option
// names used by the model pricing configuration.
var pricingSyncFieldOptionKeys = map[string]string{
	"model_ratio":                    "ModelRatio",
	"completion_ratio":               "CompletionRatio",
	"cache_ratio":                    "CacheRatio",
	"create_cache_ratio":             "CreateCacheRatio",
	"image_ratio":                    "ImageRatio",
	"audio_ratio":                    "AudioRatio",
	"audio_completion_ratio":         "AudioCompletionRatio",
	"model_price":                    "ModelPrice",
	billing_setting.BillingModeField: "billing_setting.billing_mode",
	billing_setting.BillingExprField: "billing_setting.billing_expr",
}

var (
	pricingModelVendorPrefixPattern = regexp.MustCompile(`^[a-z0-9_.-]+/`)
	pricingModelRegionPrefixPattern = regexp.MustCompile(`^[a-z]{2}:`)
	// -free marks a separate free tier, not an alternative spelling of the paid
	// model. Stripping it here would match a free model against a paid upstream
	// entry and start charging for something the operator publishes as free.
	pricingModelVariantSuffixPattern = regexp.MustCompile(`-(?:latest|preview)$`)
	pricingModelDate8SuffixPattern   = regexp.MustCompile(`-(?:19|20)\d{6}$`)
	pricingModelDate6SuffixPattern   = regexp.MustCompile(`-\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])$`)
)

// normalizePricingModelName derives the comparison key used to match a local
// model against upstream spelling variants. It is never written back: pricing
// changes always keep the local model name.
func normalizePricingModelName(name string) string {
	normalized := strings.ToLower(strings.TrimSpace(name))
	for {
		trimmed := pricingModelVendorPrefixPattern.ReplaceAllString(normalized, "")
		trimmed = pricingModelRegionPrefixPattern.ReplaceAllString(trimmed, "")
		if trimmed == normalized {
			break
		}
		normalized = trimmed
	}
	for {
		trimmed := pricingModelVariantSuffixPattern.ReplaceAllString(normalized, "")
		if trimmed == normalized {
			break
		}
		normalized = trimmed
	}
	normalized = pricingModelDate8SuffixPattern.ReplaceAllString(normalized, "")
	normalized = pricingModelDate6SuffixPattern.ReplaceAllString(normalized, "")
	normalized = strings.NewReplacer(".", "-", "_", "-").Replace(normalized)
	return normalized
}

type pricingAutoSyncConfig struct {
	Enabled        bool
	IntervalHours  int
	ChannelIDs     []int
	IncludePresets bool
	AddModels      bool
	LastRun        int64
}

// pricingAutoSyncSource is one successfully fetched upstream ready for
// matching. Data has already been normalized by effectivePricingSyncData.
type pricingAutoSyncSource struct {
	// Preset marks a built-in baseline source (models.dev / official ratios).
	// A preset fills gaps but never overwrites a price the operator already
	// set, so an intentional markup or discount survives every sync.
	Preset bool
	Name   string
	Data   map[string]any
}

type pricingAutoSyncError struct {
	Source string `json:"source"`
	Error  string `json:"error"`
}

type pricingAutoSyncResult struct {
	RanAt               int64                  `json:"ran_at"`
	Applied             int                    `json:"applied"`
	Unchanged           int                    `json:"unchanged"`
	CreatedModels       []string               `json:"created_models"`
	Errors              []pricingAutoSyncError `json:"errors"`
	Sources             []string               `json:"sources"`
	MatchedByName       int                    `json:"matched_by_name"`
	MatchedByNormalized int                    `json:"matched_by_normalized"`
	Unmatched           []string               `json:"unmatched"`
	DryRun              bool                   `json:"dry_run,omitempty"`
}

type pricingAutoSyncSelection struct {
	ModelName string
	Overrides map[string]any
}

type pricingAutoSyncPlan struct {
	Selections          []pricingAutoSyncSelection
	ModelsToCreate      []string
	MatchedByName       int
	MatchedByNormalized int
	Unmatched           []string
	Scanned             int
}

var pricingAutoSyncRunMu sync.Mutex

func parsePricingAutoSyncBool(value string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	default:
		return fallback
	}
}

func parsePricingAutoSyncInterval(value string) int {
	hours, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return defaultPricingAutoSyncIntervalHours
	}
	if hours < minPricingAutoSyncIntervalHours {
		return minPricingAutoSyncIntervalHours
	}
	if hours > maxPricingAutoSyncIntervalHours {
		return maxPricingAutoSyncIntervalHours
	}
	return hours
}

func parsePricingAutoSyncChannelIDs(value string) []int {
	value = strings.TrimSpace(value)
	if value == "" || value == "null" {
		return nil
	}
	var ids []int
	if err := common.UnmarshalJsonStr(value, &ids); err != nil {
		common.SysError(common.LogText("invalid %s option: %s", pricingAutoSyncChannelIDsOption, err.Error()))
		return nil
	}
	seen := make(map[int]struct{}, len(ids))
	result := make([]int, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	sort.Ints(result)
	return result
}

func readPricingAutoSyncConfig() pricingAutoSyncConfig {
	common.OptionMapRWMutex.RLock()
	enabled := common.OptionMap[pricingAutoSyncEnabledOption]
	interval := common.OptionMap[pricingAutoSyncIntervalHoursOption]
	channelIDs := common.OptionMap[pricingAutoSyncChannelIDsOption]
	includePresets := common.OptionMap[pricingAutoSyncIncludePresetsOption]
	addModels := common.OptionMap[pricingAutoSyncAddModelsOption]
	lastRun := common.OptionMap[pricingAutoSyncLastRunOption]
	common.OptionMapRWMutex.RUnlock()

	lastRunSeconds, _ := strconv.ParseInt(strings.TrimSpace(lastRun), 10, 64)
	return pricingAutoSyncConfig{
		Enabled:        parsePricingAutoSyncBool(enabled, false),
		IntervalHours:  parsePricingAutoSyncInterval(interval),
		ChannelIDs:     parsePricingAutoSyncChannelIDs(channelIDs),
		IncludePresets: parsePricingAutoSyncBool(includePresets, true),
		AddModels:      parsePricingAutoSyncBool(addModels, false),
		LastRun:        lastRunSeconds,
	}
}

func pricingAutoSyncDisplayName(upstream dto.UpstreamDTO) string {
	if upstream.ID != 0 {
		return fmt.Sprintf("%s(%d)", upstream.Name, upstream.ID)
	}
	return upstream.Name
}

// buildPricingAutoSyncUpstreams assembles the ordered upstream list. Channels
// come first (id ascending), then models.dev and the official preset. An empty
// decodes to an empty list. When no ids are configured every enabled channel
// with a base URL is used; explicitly selected ids are used as given so a
// temporarily disabled channel can still provide prices.
func buildPricingAutoSyncUpstreams(cfg pricingAutoSyncConfig) ([]dto.UpstreamDTO, error) {
	var (
		channels []*model.Channel
		err      error
	)
	if len(cfg.ChannelIDs) > 0 {
		channels, err = model.GetChannelsByIds(cfg.ChannelIDs)
	} else {
		channels, err = model.GetAllChannels(0, 0, true, true)
	}
	if err != nil {
		return nil, fmt.Errorf("query channels: %w", err)
	}

	upstreams := make([]dto.UpstreamDTO, 0, len(channels)+2)
	for _, channel := range channels {
		if len(cfg.ChannelIDs) == 0 && channel.Status != common.ChannelStatusEnabled {
			continue
		}
		baseURL := strings.TrimRight(strings.TrimSpace(channel.GetBaseURL()), "/")
		if !strings.HasPrefix(baseURL, "http") {
			continue
		}
		endpoint := ""
		if channel.Type == constant.ChannelTypeOpenRouter {
			endpoint = "openrouter"
		}
		upstreams = append(upstreams, dto.UpstreamDTO{
			ID:       channel.Id,
			Name:     channel.Name,
			BaseURL:  baseURL,
			Endpoint: endpoint,
		})
	}
	sort.SliceStable(upstreams, func(i, j int) bool { return upstreams[i].ID < upstreams[j].ID })

	if cfg.IncludePresets {
		upstreams = append(upstreams,
			dto.UpstreamDTO{Name: modelsDevPresetName, BaseURL: modelsDevPresetBaseURL, Endpoint: modelsDevPath},
			dto.UpstreamDTO{Name: officialRatioPresetName, BaseURL: officialRatioPresetBaseURL, Endpoint: officialRatioPresetEndpoint},
		)
	}
	return upstreams, nil
}

// pricingAutoSyncMatchedValues keeps the source's baseline flag next to the
// values it offers, so a preset can be told apart while choosing a field.
type pricingAutoSyncMatchedValues struct {
	Values map[string]any
	Preset bool
}

type pricingAutoSyncSourceIndex struct {
	preset     bool
	name       string
	values     map[string]map[string]any
	normalized map[string]string
}

func newPricingAutoSyncSourceIndex(source pricingAutoSyncSource) pricingAutoSyncSourceIndex {
	values := make(map[string]map[string]any)
	for _, field := range pricingSyncFields {
		for name, raw := range valueMap(source.Data[field]) {
			if values[name] == nil {
				values[name] = make(map[string]any)
			}
			values[name][field] = normalizeSyncValue(field, raw)
		}
	}

	normalized := make(map[string]string)
	scores := make(map[string]int)
	for name, fields := range values {
		key := normalizePricingModelName(name)
		if key == "" {
			continue
		}
		current, exists := normalized[key]
		// Prefer the richest spelling, then the lexicographically smallest one
		// so a normalized match is deterministic.
		if !exists || len(fields) > scores[key] || (len(fields) == scores[key] && name < current) {
			normalized[key] = name
			scores[key] = len(fields)
		}
	}
	return pricingAutoSyncSourceIndex{preset: source.Preset, name: source.Name, values: values, normalized: normalized}
}

func (index pricingAutoSyncSourceIndex) match(localName, normalizedName string) (string, bool) {
	if _, exists := index.values[localName]; exists {
		return localName, true
	}
	if upstreamName, exists := index.normalized[normalizedName]; exists {
		return upstreamName, false
	}
	return "", false
}

func localPricingSyncValuesByName(localData map[string]any) map[string]map[string]any {
	values := make(map[string]map[string]any)
	for _, field := range pricingSyncFields {
		for name, raw := range valueMap(localData[field]) {
			if values[name] == nil {
				values[name] = make(map[string]any)
			}
			values[name][field] = normalizeSyncValue(field, raw)
		}
	}
	return values
}

func collectPricingAutoSyncLocalNames(localData map[string]any, enabled []string) []string {
	set := make(map[string]struct{})
	for _, name := range enabled {
		name = strings.TrimSpace(name)
		if name != "" {
			set[name] = struct{}{}
		}
	}
	// A site with no enabled models yet still gets its configured prices
	// refreshed, so a fresh deployment is not silently skipped.
	if len(set) == 0 {
		for name := range localPricingSyncValuesByName(localData) {
			set[name] = struct{}{}
		}
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func pricingAutoSyncFieldOption(field string) (string, bool) {
	option, exists := pricingSyncFieldOptionKeys[field]
	return option, exists
}

func buildPricingAutoSyncPlan(localData map[string]any, localNames []string, sources []pricingAutoSyncSource, addModels bool, catalog map[string]bool) pricingAutoSyncPlan {
	plan := pricingAutoSyncPlan{
		Selections:     make([]pricingAutoSyncSelection, 0),
		ModelsToCreate: make([]string, 0),
		Unmatched:      make([]string, 0),
		Scanned:        len(localNames),
	}
	indexes := make([]pricingAutoSyncSourceIndex, 0, len(sources))
	for _, source := range sources {
		indexes = append(indexes, newPricingAutoSyncSourceIndex(source))
	}
	localValues := localPricingSyncValuesByName(localData)

	for _, localName := range localNames {
		normalizedName := normalizePricingModelName(localName)
		local := localValues[localName]
		matchedValues := make([]pricingAutoSyncMatchedValues, 0, len(indexes))
		matchedExact := false
		matchedNormalized := false
		for _, index := range indexes {
			upstreamName, exact := index.match(localName, normalizedName)
			if upstreamName == "" {
				continue
			}
			matchedValues = append(matchedValues, pricingAutoSyncMatchedValues{
				Values: index.values[upstreamName],
				Preset: index.preset,
			})
			if exact {
				matchedExact = true
			} else {
				matchedNormalized = true
			}
		}

		if len(matchedValues) == 0 {
			plan.Unmatched = append(plan.Unmatched, localName)
			continue
		}
		if matchedExact {
			plan.MatchedByName++
		} else if matchedNormalized {
			plan.MatchedByNormalized++
		}

		overrides := make(map[string]any)
		expressionPriority := local[billing_setting.BillingModeField] == billing_setting.BillingModeTieredExpr
		if !expressionPriority {
			for _, matched := range matchedValues {
				if matched.Values[billing_setting.BillingModeField] == billing_setting.BillingModeTieredExpr {
					expressionPriority = true
					break
				}
			}
		}

		if expressionPriority {
			// Expression pricing supersedes numeric fields. Only sources that
			// actually carry an expression participate, matching the manual
			// sync preview's precedence.
			for _, field := range []string{billing_setting.BillingModeField, billing_setting.BillingExprField} {
				_, hasCurrent := local[field]
				for _, matched := range matchedValues {
					if matched.Preset && hasCurrent {
						continue
					}
					values := matched.Values
					if values[billing_setting.BillingModeField] != billing_setting.BillingModeTieredExpr {
						continue
					}
					upstreamValue, exists := values[field]
					if !exists {
						continue
					}
					option, ok := pricingAutoSyncFieldOption(field)
					if !ok {
						continue
					}
					if current, hasCurrent := local[field]; !hasCurrent || !valuesEqual(current, upstreamValue) {
						overrides[option] = upstreamValue
					}
					break
				}
			}
		} else {
			for _, field := range pricingSyncFields {
				option, ok := pricingAutoSyncFieldOption(field)
				if !ok {
					continue
				}
				_, hasLocalField := local[field]
				for _, matched := range matchedValues {
					// A preset only fills a gap; it never overwrites a price the
					// operator already configured for this model.
					if matched.Preset && hasLocalField {
						continue
					}
					upstreamValue, exists := matched.Values[field]
					if !exists {
						continue
					}
					if current, hasCurrent := local[field]; !hasCurrent || !valuesEqual(current, upstreamValue) {
						overrides[option] = upstreamValue
					}
					break
				}
			}
		}

		if len(overrides) > 0 {
			plan.Selections = append(plan.Selections, pricingAutoSyncSelection{ModelName: localName, Overrides: overrides})
		}
	}

	if addModels {
		catalogNormalized := make(map[string]struct{}, len(catalog))
		for name := range catalog {
			key := normalizePricingModelName(name)
			if key != "" {
				catalogNormalized[key] = struct{}{}
			}
		}
		seen := make(map[string]struct{})
		for _, index := range indexes {
			for upstreamName := range index.values {
				if upstreamName == "" || catalog[upstreamName] {
					continue
				}
				key := normalizePricingModelName(upstreamName)
				if _, exists := catalogNormalized[key]; exists {
					continue
				}
				if _, exists := seen[upstreamName]; exists {
					continue
				}
				seen[upstreamName] = struct{}{}
				plan.ModelsToCreate = append(plan.ModelsToCreate, upstreamName)
			}
		}
		sort.Strings(plan.ModelsToCreate)
	}

	if len(plan.Unmatched) > maxPricingAutoSyncUnmatched {
		plan.Unmatched = plan.Unmatched[:maxPricingAutoSyncUnmatched]
	}
	return plan
}

// filterNoopPricingSelections drops selections whose merged configuration is
// already what the model stores. A model-level price can be configured without
// touching the global option maps, so the plan's comparison against those maps
// occasionally reports a change that is already applied; counting those would
// make every scheduled run report work it did not do.
func filterNoopPricingSelections(selections []pricingAutoSyncSelection, configs map[string]model.PricingValues) []pricingAutoSyncSelection {
	if len(selections) == 0 {
		return selections
	}
	filtered := make([]pricingAutoSyncSelection, 0, len(selections))
	for _, selection := range selections {
		configured := configs[selection.ModelName]
		if selectionIsNoop(configured, selection.Overrides) {
			continue
		}
		filtered = append(filtered, selection)
	}
	return filtered
}

func selectionIsNoop(configured model.PricingValues, overrides map[string]any) bool {
	for key, value := range overrides {
		current, exists := configured[key]
		if !exists {
			if value == nil {
				continue
			}
			return false
		}
		if !valuesEqual(current, value) {
			return false
		}
	}
	return true
}

func buildPricingAutoSyncChanges(selections []pricingAutoSyncSelection, configs map[string]model.PricingValues) []model.ModelPricingChange {
	changes := make([]model.ModelPricingChange, 0, len(selections))
	for _, selection := range selections {
		configured := configs[selection.ModelName]
		if configured == nil {
			configured = model.PricingValues{}
		}
		pricing := make(model.PricingValues, len(configured)+len(selection.Overrides))
		for key, value := range configured {
			pricing[key] = value
		}
		for key, value := range selection.Overrides {
			pricing[key] = value
		}
		changes = append(changes, model.ModelPricingChange{
			ModelName:       selection.ModelName,
			ExpectedVersion: model.ModelPricingVersion(configured),
			Pricing:         pricing,
		})
	}
	return changes
}

func snapshotPricingConfigs(names []string) (map[string]model.PricingValues, error) {
	configs := make(map[string]model.PricingValues, len(names))
	if len(names) == 0 {
		return configs, nil
	}
	snapshot, err := model.GetModelPricingSnapshot(names)
	if err != nil {
		return nil, err
	}
	for _, entry := range snapshot.Entries {
		configs[entry.ModelName] = entry.Configured
	}
	return configs, nil
}

// applyPricingAutoSyncSelections writes every selected model in one versioned
// transaction. On an optimistic-lock conflict it reloads the current versions
// and retries once; a second conflict is reported and skipped.
func applyPricingAutoSyncSelections(selections []pricingAutoSyncSelection, configs map[string]model.PricingValues) (int, []pricingAutoSyncError) {
	if len(selections) == 0 {
		return 0, nil
	}
	changes := buildPricingAutoSyncChanges(selections, configs)
	err := model.UpdateModelPricing(changes)
	if err == nil {
		return len(changes), nil
	}
	if errors.Is(err, model.ErrModelPricingConflict) {
		names := make([]string, 0, len(selections))
		for _, selection := range selections {
			names = append(names, selection.ModelName)
		}
		refreshed, snapshotErr := snapshotPricingConfigs(names)
		if snapshotErr == nil {
			if retryErr := model.UpdateModelPricing(buildPricingAutoSyncChanges(selections, refreshed)); retryErr == nil {
				return len(changes), nil
			} else {
				err = retryErr
			}
		} else {
			err = fmt.Errorf("%w (reload failed: %v)", err, snapshotErr)
		}
	}
	return 0, []pricingAutoSyncError{{Source: "local", Error: err.Error()}}
}

func readPricingAutoSyncCatalog(addModels bool) (map[string]bool, error) {
	catalog := make(map[string]bool)
	if !addModels {
		return catalog, nil
	}
	names, err := model.GetAllModelNames()
	if err != nil {
		return nil, fmt.Errorf("query model catalog: %w", err)
	}
	for _, name := range names {
		catalog[name] = true
	}
	return catalog, nil
}

// runPricingAutoSync executes one synchronization. The caller owns the run
// mutex. It reports source-level failures in the result and returns an error
// only when the run cannot be attempted at all.
func runPricingAutoSync(ctx context.Context, cfg pricingAutoSyncConfig, dryRun bool) (pricingAutoSyncResult, error) {
	result := pricingAutoSyncResult{
		RanAt:         common.GetTimestamp(),
		CreatedModels: make([]string, 0),
		Errors:        make([]pricingAutoSyncError, 0),
		Sources:       make([]string, 0),
		Unmatched:     make([]string, 0),
	}

	upstreams, err := buildPricingAutoSyncUpstreams(cfg)
	if err != nil {
		return result, err
	}
	if len(upstreams) == 0 {
		return result, errors.New("no valid upstream channel")
	}
	for _, upstream := range upstreams {
		result.Sources = append(result.Sources, pricingAutoSyncDisplayName(upstream))
	}

	fetched := fetchUpstreamPricingData(ctx, upstreams, defaultTimeoutSeconds)
	sources := make([]pricingAutoSyncSource, 0, len(fetched))
	presetSources := make(map[string]bool, 2)
	if cfg.IncludePresets {
		presetSources[modelsDevPresetName] = true
		presetSources[officialRatioPresetName] = true
	}
	for _, item := range fetched {
		if item.Err != "" {
			result.Errors = append(result.Errors, pricingAutoSyncError{Source: item.Name, Error: item.Err})
			continue
		}
		sources = append(sources, pricingAutoSyncSource{
			Name:   item.Name,
			Data:   effectivePricingSyncData(item.Data),
			Preset: presetSources[item.Name],
		})
	}

	catalog, err := readPricingAutoSyncCatalog(cfg.AddModels)
	if err != nil {
		return result, err
	}

	localData := effectivePricingSyncData(getLocalPricingSyncData())
	// Sync only models this site actually offers. The local pricing options also
	// carry thousands of imported catalog entries nobody routes to; rewriting
	// them from a baseline source would be noise at best and a price change the
	// operator never asked for at worst.
	localNames := collectPricingAutoSyncLocalNames(localData, model.GetEnabledModels())
	plan := buildPricingAutoSyncPlan(localData, localNames, sources, cfg.AddModels, catalog)
	configs, err := snapshotPricingConfigs(localNames)
	if err != nil {
		return result, err
	}
	plan.Selections = filterNoopPricingSelections(plan.Selections, configs)

	result.Unchanged = plan.Scanned - len(plan.Selections)
	result.MatchedByName = plan.MatchedByName
	result.MatchedByNormalized = plan.MatchedByNormalized
	result.Unmatched = append(result.Unmatched, plan.Unmatched...)
	result.DryRun = dryRun

	if dryRun {
		// Report what a real run would write without touching the database.
		result.Applied = len(plan.Selections)
		result.CreatedModels = append(result.CreatedModels, plan.ModelsToCreate...)
		return result, nil
	}

	applied, applyErrors := applyPricingAutoSyncSelections(plan.Selections, configs)
	result.Errors = append(result.Errors, applyErrors...)
	result.Applied = applied
	if cfg.AddModels && len(plan.ModelsToCreate) > 0 {
		created, createErr := model.CreateMissingModels(plan.ModelsToCreate)
		if createErr != nil {
			result.Errors = append(result.Errors, pricingAutoSyncError{Source: "local", Error: fmt.Sprintf("create models: %v", createErr)})
		} else {
			result.CreatedModels = append(result.CreatedModels, created...)
		}
	}
	return result, nil
}

func savePricingAutoSyncState(result pricingAutoSyncResult) {
	encoded, err := common.Marshal(result)
	if err != nil {
		common.SysError(common.LogText("failed to encode pricing auto sync result: %s", err.Error()))
		return
	}
	values := map[string]string{
		pricingAutoSyncLastRunOption:    strconv.FormatInt(result.RanAt, 10),
		pricingAutoSyncLastResultOption: string(encoded),
	}
	if err := model.UpdateOptionsBulk(values); err != nil {
		common.SysError(common.LogText("failed to persist pricing auto sync state: %s", err.Error()))
	}
}

// RunPricingAutoSync handles POST /api/ratio_sync/auto/run. It runs the same
// synchronization as the scheduler; dry_run computes the plan without writing
// pricing, catalog records or run state.
func RunPricingAutoSync(c *gin.Context) {
	var request struct {
		DryRun bool `json:"dry_run"`
	}
	if c.Request.Body != nil {
		if err := common.DecodeJson(c.Request.Body, &request); err != nil && !errors.Is(err, io.EOF) {
			common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid request parameter format"))
			return
		}
	}

	if !pricingAutoSyncRunMu.TryLock() {
		common.ApiErrorStatus(c, http.StatusConflict, common.NewMessage("Pricing auto sync is already running"))
		return
	}
	defer pricingAutoSyncRunMu.Unlock()

	cfg := readPricingAutoSyncConfig()
	result, err := runPricingAutoSync(c.Request.Context(), cfg, request.DryRun)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !request.DryRun {
		savePricingAutoSyncState(result)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

func pricingAutoSyncDue(now int64, cfg pricingAutoSyncConfig) bool {
	if !cfg.Enabled {
		return false
	}
	if cfg.LastRun <= 0 {
		return true
	}
	return now-cfg.LastRun >= int64(cfg.IntervalHours)*3600
}

func pricingAutoSyncTick() {
	if !common.IsMasterNode {
		return
	}
	cfg := readPricingAutoSyncConfig()
	if !pricingAutoSyncDue(common.GetTimestamp(), cfg) {
		return
	}
	if !pricingAutoSyncRunMu.TryLock() {
		return
	}
	defer pricingAutoSyncRunMu.Unlock()

	// A manual run may have completed while this tick waited for the lock.
	cfg = readPricingAutoSyncConfig()
	if !pricingAutoSyncDue(common.GetTimestamp(), cfg) {
		return
	}

	result, err := runPricingAutoSync(context.Background(), cfg, false)
	if err != nil {
		result.RanAt = common.GetTimestamp()
		result.CreatedModels = []string{}
		result.Sources = []string{}
		result.Unmatched = []string{}
		result.Errors = append(result.Errors, pricingAutoSyncError{Source: "local", Error: err.Error()})
	}
	savePricingAutoSyncState(result)
}

// StartPricingAutoSyncTask starts the minute-based scheduler. It only acts on
// the master node and waits for the first tick, so a restart never triggers an
// immediate upstream fetch.
func StartPricingAutoSyncTask() {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			pricingAutoSyncTick()
		}
	}()
}
