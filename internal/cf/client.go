package cf

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"cfmon/internal/config"
)

const apiBase = "https://api.cloudflare.com/client/v4"

type Client struct {
	cfg  config.Config
	http *http.Client
	demo bool
}

func NewClient(cfg config.Config, demo bool) *Client {
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: 15 * time.Second},
		demo: demo,
	}
}

func (c *Client) Fetch(period Period) (Snapshot, error) {
	if c.demo {
		return DemoSnapshot(period), nil
	}

	snap := Snapshot{
		AccountName: shortID(c.cfg.AccountID),
		PlanName:    "Free",
		FetchedAt:   time.Now(),
		Period:      period,
	}

	if c.cfg.APIToken == "" || c.cfg.AccountID == "" ||
		strings.HasPrefix(c.cfg.AccountID, "masukkan_") ||
		strings.HasPrefix(c.cfg.APIToken, "masukkan_") {
		snap.Events = []EventItem{{
			Time:    time.Now().Format("15:04:05"),
			Level:   "ERR",
			Message: "Isi account_id dan api_token dulu di " + config.Path(),
		}}
		return snap, nil
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	var fetchErrs []string

	addErr := func(src string, err error) {
		mu.Lock()
		fetchErrs = append(fetchErrs, fmt.Sprintf("%s: %v", src, err))
		mu.Unlock()
	}

	addEvent := func(level, msg string) {
		mu.Lock()
		snap.Events = append(snap.Events, EventItem{
			Time:    time.Now().Format("15:04:05"),
			Level:   level,
			Message: msg,
		})
		mu.Unlock()
	}

	// 1. Account info
	wg.Add(1)
	go func() {
		defer wg.Done()
		var res struct {
			Success bool `json:"success"`
			Result  struct {
				Name string `json:"name"`
			} `json:"result"`
		}
		if err := c.getJSON(fmt.Sprintf("%s/accounts/%s", apiBase, c.cfg.AccountID), &res); err != nil {
			addErr("account", err)
			return
		}
		if res.Success && res.Result.Name != "" {
			mu.Lock()
			snap.AccountName = res.Result.Name
			mu.Unlock()
		}
	}()

	// 2. Zones / Custom Domains (selektif)
	var zoneIDs []string
	zoneMap := map[string]string{}
	if c.cfg.Services.Zones {
		var zRes struct {
			Success bool `json:"success"`
			Result  []struct {
				ID     string `json:"id"`
				Name   string `json:"name"`
				Status string `json:"status"`
			} `json:"result"`
		}
		if err := c.getJSON(apiBase+"/zones?per_page=50", &zRes); err != nil {
			addErr("zones", err)
		} else if zRes.Success {
			for _, z := range zRes.Result {
				zoneIDs = append(zoneIDs, z.ID)
				zoneMap[z.ID] = z.Name
				snap.TopDomains = append(snap.TopDomains, DomainStat{
					Name:   z.Name,
					Status: z.Status,
				})
			}
		}
	}

	// 3. Pages Projects (selektif)
	var pagesBuildsMonth int64
	if c.cfg.Services.Pages {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var pRes struct {
				Success bool `json:"success"`
				Result  []struct {
					Name             string `json:"name"`
					Subdomain        string `json:"subdomain"`
					LatestDeployment *struct {
						CreatedOn   string `json:"created_on"`
						LatestStage struct {
							Status string `json:"status"`
						} `json:"latest_stage"`
					} `json:"latest_deployment"`
				} `json:"result"`
			}
			url := fmt.Sprintf("%s/accounts/%s/pages/projects", apiBase, c.cfg.AccountID)
			if err := c.getJSON(url, &pRes); err != nil {
				addErr("pages", err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, p := range pRes.Result {
				proj := PagesProject{
					Name:      p.Name,
					Subdomain: p.Subdomain,
				}
				if p.LatestDeployment != nil {
					proj.LastDeploy = p.LatestDeployment.CreatedOn
					proj.DeployState = strings.ToUpper(p.LatestDeployment.LatestStage.Status)
					pagesBuildsMonth++
					snap.Events = append(snap.Events, EventItem{
						Time:    time.Now().Format("15:04:05"),
						Level:   "INFO",
						Message: fmt.Sprintf("Pages %s latest deploy: %s", p.Name, proj.DeployState),
					})
				}
				snap.PagesProjects = append(snap.PagesProjects, proj)
			}
		}()
	}

	// 4. D1 Databases list (selektif)
	if c.cfg.Services.D1 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var dRes struct {
				Success bool `json:"success"`
				Result  []struct {
					UUID     string `json:"uuid"`
					Name     string `json:"name"`
					FileSize int64  `json:"file_size"`
				} `json:"result"`
			}
			url := fmt.Sprintf("%s/accounts/%s/d1/database", apiBase, c.cfg.AccountID)
			if err := c.getJSON(url, &dRes); err != nil {
				addErr("d1-list", err)
				return
			}
			if dRes.Success {
				mu.Lock()
				for _, db := range dRes.Result {
					snap.D1Databases = append(snap.D1Databases, D1Database{
						Name:      db.Name,
						UUID:      db.UUID,
						SizeBytes: db.FileSize,
					})
				}
				mu.Unlock()
			}
		}()
	}

	// 5. R2 Buckets list (selektif)
	if c.cfg.Services.R2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var rRes struct {
				Success bool `json:"success"`
				Result  struct {
					Buckets []struct {
						Name         string `json:"name"`
						CreationDate string `json:"creation_date"`
					} `json:"buckets"`
				} `json:"result"`
			}
			url := fmt.Sprintf("%s/accounts/%s/r2/buckets", apiBase, c.cfg.AccountID)
			if err := c.getJSON(url, &rRes); err != nil {
				addErr("r2-list", err)
				return
			}
			if rRes.Success {
				mu.Lock()
				for _, b := range rRes.Result.Buckets {
					snap.R2Buckets = append(snap.R2Buckets, R2Bucket{
						Name:      b.Name,
						CreatedAt: b.CreationDate,
					})
				}
				mu.Unlock()
			}
		}()
	}

	// 6. Dynamic GraphQL Analytics Query
	var gqlData gqlResponse
	if c.hasAnyAnalyticsService() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := c.queryGraphQL(period, zoneIDs)
			if err != nil {
				addErr("graphql", err)
				return
			}
			for _, gErr := range res.Errors {
				addErr("gql", fmt.Errorf("%s", gErr.Message))
			}
			mu.Lock()
			gqlData = res
			mu.Unlock()
		}()
	}

	wg.Wait()

	// Siapkan 24 slot jam berurutan kronologis (dari 23 jam lalu s/d jam sekarang)
	nowLocal := time.Now().Truncate(time.Hour)
	startSlot := nowLocal.Add(-23 * time.Hour)
	hourlyReq := make([]float64, 24)
	hourlyBw := make([]float64, 24)
	hourlyCPU := make([]float64, 24)
	hourlyErr := make([]float64, 24)

	addToSlot := func(ts time.Time, target []float64, val float64) {
		slot := int(ts.Local().Truncate(time.Hour).Sub(startSlot) / time.Hour)
		if slot >= 0 && slot < 24 {
			target[slot] += val
		}
	}

	var workerReqs, workerErrs int64
	var cpuSumUs, cpuP99Max float64

	if len(gqlData.Data.Viewer.Accounts) > 0 {
		acc := gqlData.Data.Viewer.Accounts[0]

		for _, w := range acc.WorkersInvocationsAdaptive {
			workerReqs += w.Sum.Requests
			workerErrs += w.Sum.Errors
			cpuSumUs += w.Quantiles.CPUTimeP50 * float64(w.Sum.Requests)
			if w.Quantiles.CPUTimeP99 > cpuP99Max {
				cpuP99Max = w.Quantiles.CPUTimeP99
			}
			if t, err := time.Parse(time.RFC3339, w.Dimensions.DatetimeHour); err == nil {
				addToSlot(t, hourlyReq, float64(w.Sum.Requests))
				addToSlot(t, hourlyCPU, (w.Quantiles.CPUTimeP50*float64(w.Sum.Requests))/1000.0)
				addToSlot(t, hourlyErr, float64(w.Sum.Errors))
			}
		}

		var d1Read, d1Bytes int64
		for _, d := range acc.D1AnalyticsAdaptiveGroups {
			d1Read += d.Sum.RowsRead
		}
		for _, db := range snap.D1Databases {
			d1Bytes += db.SizeBytes
		}
		if d1Bytes == 0 {
			for _, s := range acc.D1StorageAdaptiveGroups {
				if s.Max.DatabaseSizeBytes > d1Bytes {
					d1Bytes = s.Max.DatabaseSizeBytes
				}
			}
		}

		bucketMaxBytes := map[string]int64{}
		for _, r := range acc.R2StorageAdaptiveGroups {
			total := r.Max.PayloadSize + r.Max.MetadataSize
			key := r.Dimensions.BucketName
			if total > bucketMaxBytes[key] {
				bucketMaxBytes[key] = total
			}
		}
		var r2Bytes int64
		for _, v := range bucketMaxBytes {
			r2Bytes += v
		}

		var r2ClassAOps int64
		for _, op := range acc.R2OperationsAdaptiveGroups {
			switch op.Dimensions.ActionType {
			case "PutObject", "CopyObject", "ListBuckets", "ListObjects",
				"CreateBucket", "DeleteBucket", "CreateMultipartUpload", "CompleteMultipartUpload":
				r2ClassAOps += op.Sum.Requests
			}
		}

		if c.cfg.Services.Workers {
			snap.Quotas = append(snap.Quotas, QuotaItem{
				Service:   "Workers",
				TabTarget: 1,
				Used:      float64(workerReqs),
				Limit:     100_000,
				UsedText:  FormatCompact(float64(workerReqs)),
				LimitText: "100K req",
			})
		}
		if c.cfg.Services.Pages {
			snap.Quotas = append(snap.Quotas,
				QuotaItem{
					Service:   "Pages Builds",
					TabTarget: 2,
					Used:      float64(pagesBuildsMonth),
					Limit:     500,
					UsedText:  fmt.Sprintf("%d", pagesBuildsMonth),
					LimitText: "500 builds",
				},
				QuotaItem{
					Service:   "Pages Functions",
					TabTarget: 2,
					Used:      0,
					Limit:     100_000,
					UsedText:  "0",
					LimitText: "100K req",
				},
			)
		}
		if c.cfg.Services.D1 {
			snap.Quotas = append(snap.Quotas,
				QuotaItem{
					Service:   "D1 Rows Read",
					TabTarget: 3,
					Used:      float64(d1Read),
					Limit:     5_000_000,
					UsedText:  FormatCompact(float64(d1Read)),
					LimitText: "5M rows",
				},
				QuotaItem{
					Service:   "D1 Storage",
					TabTarget: 3,
					Used:      float64(d1Bytes),
					Limit:     5 * 1024 * 1024 * 1024,
					UsedText:  FormatBytes(d1Bytes),
					LimitText: "5 GB",
				},
			)
		}
		if c.cfg.Services.R2 {
			snap.Quotas = append(snap.Quotas,
				QuotaItem{
					Service:   "R2 Storage",
					TabTarget: 4,
					Used:      float64(r2Bytes),
					Limit:     10 * 1024 * 1024 * 1024,
					UsedText:  FormatBytes(r2Bytes),
					LimitText: "10 GB",
				},
				QuotaItem{
					Service:   "R2 Operations",
					TabTarget: 4,
					Used:      float64(r2ClassAOps),
					Limit:     1_000_000,
					UsedText:  FormatCompact(float64(r2ClassAOps)),
					LimitText: "1M ops",
				},
			)
		}
	}

	// Zone HTTP Analytics
	var zoneReqs, zoneBytes, zoneCached int64
	domainReqTotals := map[string]int64{}
	for _, z := range gqlData.Data.Viewer.Zones {
		name := zoneMap[z.ZoneTag]
		for _, g := range z.HTTPRequests1hGroups {
			zoneReqs += g.Sum.Requests
			zoneBytes += g.Sum.Bytes
			zoneCached += g.Sum.CachedBytes
			domainReqTotals[name] += g.Sum.Requests
			if t, err := time.Parse(time.RFC3339, g.Dimensions.Datetime); err == nil {
				addToSlot(t, hourlyReq, float64(g.Sum.Requests))
				addToSlot(t, hourlyBw, float64(g.Sum.Bytes))
			}
		}
	}

	if c.cfg.Services.Zones {
		snap.Quotas = append(snap.Quotas, QuotaItem{
			Service:   "Custom Domains",
			TabTarget: 5,
			Used:      float64(len(snap.TopDomains)),
			Limit:     100,
			UsedText:  fmt.Sprintf("%d", len(snap.TopDomains)),
			LimitText: "100 domains",
		})
		for i := range snap.TopDomains {
			req := domainReqTotals[snap.TopDomains[i].Name]
			snap.TopDomains[i].Requests = req
			if zoneReqs > 0 {
				snap.TopDomains[i].SharePct = int((req * 100) / zoneReqs)
			}
		}
		sort.Slice(snap.TopDomains, func(i, j int) bool {
			return snap.TopDomains[i].Requests > snap.TopDomains[j].Requests
		})
	}

	snap.TotalRequests = workerReqs + zoneReqs
	snap.TotalBandwidthBytes = zoneBytes
	if zoneBytes > 0 {
		snap.CacheHitPct = (float64(zoneCached) / float64(zoneBytes)) * 100
	}
	snap.WorkersCPUMs = cpuSumUs / 1000.0
	snap.WorkersCPUP99Ms = cpuP99Max / 1000.0
	snap.Error5xxCount = workerErrs
	if snap.TotalRequests > 0 {
		snap.Error5xxPct = (float64(workerErrs) / float64(snap.TotalRequests)) * 100
	}

	snap.HourlyRequests = hourlyReq
	var sumHourly float64
	for idx, v := range hourlyReq {
		sumHourly += v
		if int64(v) > snap.PeakReq {
			snap.PeakReq = int64(v)
			snap.PeakHour = startSlot.Add(time.Duration(idx) * time.Hour).Format("15:04")
		}
	}
	if snap.PeakHour == "" {
		snap.PeakHour = "--:--"
	}
	snap.AvgReq = int64(sumHourly / 24.0)
	snap.NowReq = int64(hourlyReq[23])

	snap.RequestsSeries = downsample(hourlyReq, 12)
	snap.BandwidthSeries = downsample(hourlyBw, 12)
	snap.CPUSeries = downsample(hourlyCPU, 12)
	snap.Error5xxSeries = downsample(hourlyErr, 12)

	for _, q := range snap.Quotas {
		if q.IsWarn() {
			addEvent("WARN", fmt.Sprintf("%s crossed %d%% of free tier quota", q.Service, q.Percent()))
		}
	}
	for _, e := range fetchErrs {
		addEvent("ERR", e)
	}
	if len(snap.Events) == 0 {
		addEvent("INFO", fmt.Sprintf("Connected to Cloudflare (%s) • %d services active", snap.AccountName, len(snap.Quotas)))
	}
	if len(snap.Events) > 4 {
		snap.Events = snap.Events[:4]
	}

	return snap, nil
}

func (c *Client) hasAnyAnalyticsService() bool {
	s := c.cfg.Services
	return s.Workers || s.D1 || s.R2 || s.Zones
}

type gqlResponse struct {
	Data struct {
		Viewer struct {
			Accounts []struct {
				WorkersInvocationsAdaptive []struct {
					Sum struct {
						Requests int64 `json:"requests"`
						Errors   int64 `json:"errors"`
					} `json:"sum"`
					Quantiles struct {
						CPUTimeP50 float64 `json:"cpuTimeP50"`
						CPUTimeP99 float64 `json:"cpuTimeP99"`
					} `json:"quantiles"`
					Dimensions struct {
						DatetimeHour string `json:"datetimeHour"`
					} `json:"dimensions"`
				} `json:"workersInvocationsAdaptive"`

				D1AnalyticsAdaptiveGroups []struct {
					Sum struct {
						RowsRead    int64 `json:"rowsRead"`
						RowsWritten int64 `json:"rowsWritten"`
					} `json:"sum"`
				} `json:"d1AnalyticsAdaptiveGroups"`

				D1StorageAdaptiveGroups []struct {
					Max struct {
						DatabaseSizeBytes int64 `json:"databaseSizeBytes"`
					} `json:"max"`
				} `json:"d1StorageAdaptiveGroups"`

				R2StorageAdaptiveGroups []struct {
					Dimensions struct {
						BucketName string `json:"bucketName"`
					} `json:"dimensions"`
					Max struct {
						PayloadSize  int64 `json:"payloadSize"`
						MetadataSize int64 `json:"metadataSize"`
					} `json:"max"`
				} `json:"r2StorageAdaptiveGroups"`

				R2OperationsAdaptiveGroups []struct {
					Sum struct {
						Requests int64 `json:"requests"`
					} `json:"sum"`
					Dimensions struct {
						ActionType string `json:"actionType"`
					} `json:"dimensions"`
				} `json:"r2OperationsAdaptiveGroups"`
			} `json:"accounts"`

			Zones []struct {
				ZoneTag              string `json:"zoneTag"`
				HTTPRequests1hGroups []struct {
					Dimensions struct {
						Datetime string `json:"datetime"`
					} `json:"dimensions"`
					Sum struct {
						Requests    int64 `json:"requests"`
						Bytes       int64 `json:"bytes"`
						CachedBytes int64 `json:"cachedBytes"`
					} `json:"sum"`
				} `json:"httpRequests1hGroups"`
			} `json:"zones"`
		} `json:"viewer"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

func (c *Client) queryGraphQL(period Period, zoneIDs []string) (gqlResponse, error) {
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	start := now.Add(-24 * time.Hour)
	quotaStart := todayStart
	if period == PeriodCycle {
		start = monthStart
		quotaStart = monthStart
	}

	var accBlocks []string
	if c.cfg.Services.Workers {
		accBlocks = append(accBlocks, `
			workersInvocationsAdaptive(limit: 1000, filter: {datetime_geq: $datetimeStart, datetime_leq: $datetimeEnd}) {
				sum { requests errors }
				quantiles { cpuTimeP50 cpuTimeP99 }
				dimensions { datetimeHour }
			}`)
	}
	if c.cfg.Services.D1 {
		accBlocks = append(accBlocks, `
			d1AnalyticsAdaptiveGroups(limit: 1000, filter: {date_geq: $quotaDateStart}) {
				sum { rowsRead rowsWritten }
			}
			d1StorageAdaptiveGroups(limit: 100, filter: {date_geq: $monthDateStart}) {
				max { databaseSizeBytes }
			}`)
	}
	if c.cfg.Services.R2 {
		accBlocks = append(accBlocks, `
			r2StorageAdaptiveGroups(limit: 100, filter: {datetime_geq: $monthDatetimeStart}) {
				dimensions { bucketName }
				max { payloadSize metadataSize }
			}
			r2OperationsAdaptiveGroups(limit: 1000, filter: {datetime_geq: $monthDatetimeStart}) {
				sum { requests }
				dimensions { actionType }
			}`)
	}

	zoneBlock := ""
	varDef := `$accountTag: string!, $quotaDateStart: Date!, $monthDateStart: Date!, $monthDatetimeStart: Time!, $datetimeStart: Time!, $datetimeEnd: Time!`
	vars := map[string]any{
		"accountTag":         c.cfg.AccountID,
		"quotaDateStart":     quotaStart.Format("2006-01-02"),
		"monthDateStart":     monthStart.Format("2006-01-02"),
		"monthDatetimeStart": monthStart.Format(time.RFC3339),
		"datetimeStart":      start.Format(time.RFC3339),
		"datetimeEnd":        now.Format(time.RFC3339),
	}

	if c.cfg.Services.Zones && len(zoneIDs) > 0 {
		varDef += `, $zoneTags: [string!]`
		vars["zoneTags"] = zoneIDs
		zoneBlock = `
			zones(filter: {zoneTag_in: $zoneTags}) {
				zoneTag
				httpRequests1hGroups(limit: 744, filter: {datetime_geq: $datetimeStart, datetime_leq: $datetimeEnd}) {
					dimensions { datetime }
					sum { requests bytes cachedBytes }
				}
			}`
	}

	query := fmt.Sprintf(`query(%s) {
		viewer {
			accounts(filter: {accountTag: $accountTag}) {
				%s
			}
			%s
		}
	}`, varDef, strings.Join(accBlocks, "\n"), zoneBlock)

	payload, _ := json.Marshal(map[string]any{
		"query":     query,
		"variables": vars,
	})

	req, err := http.NewRequest(http.MethodPost, apiBase+"/graphql", bytes.NewReader(payload))
	if err != nil {
		return gqlResponse{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return gqlResponse{}, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return gqlResponse{}, fmt.Errorf("HTTP %d: %s", resp.StatusCode, extractCFError(body))
	}

	var parsed gqlResponse
	err = json.Unmarshal(body, &parsed)
	return parsed, err
}

func (c *Client) getJSON(url string, dst any) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, extractCFError(body))
	}
	return json.Unmarshal(body, dst)
}

func extractCFError(body []byte) string {
	var errRes struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if json.Unmarshal(body, &errRes) == nil && len(errRes.Errors) > 0 {
		return errRes.Errors[0].Message
	}
	msg := strings.TrimSpace(string(body))
	if len(msg) > 80 {
		msg = msg[:80] + "..."
	}
	return msg
}

func FormatCompact(v float64) string {
	switch {
	case v >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", v/1_000_000_000)
	case v >= 1_000_000:
		return fmt.Sprintf("%.1fM", v/1_000_000)
	case v >= 1_000:
		return fmt.Sprintf("%.1fK", v/1_000)
	default:
		return fmt.Sprintf("%.0f", v)
	}
}

func FormatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func shortID(id string) string {
	if len(id) <= 10 {
		return id
	}
	return id[:8] + "…"
}

func downsample(src []float64, n int) []float64 {
	if len(src) == 0 {
		return make([]float64, n)
	}
	out := make([]float64, n)
	step := len(src) / n
	if step < 1 {
		step = 1
	}
	for i := 0; i < n; i++ {
		idx := i * step
		if idx < len(src) {
			out[i] = src[idx]
		}
	}
	return out
}

func DemoSnapshot(period Period) Snapshot {
	return Snapshot{
		AccountName:         "cf-free-tier",
		PlanName:            "Free",
		FetchedAt:           time.Now(),
		Period:              period,
		TotalRequests:       48_200,
		RequestsDelta:       12.4,
		RequestsSeries:      []float64{2, 3, 3, 4, 5, 6, 7, 6, 5, 4, 4, 4},
		TotalBandwidthBytes: 412 * 1024 * 1024,
		BandwidthDelta:      6.1,
		CacheHitPct:         91.3,
		BandwidthSeries:     []float64{2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 7, 7},
		WorkersCPUMs:        14_700,
		WorkersCPUDelta:     -2.8,
		WorkersCPUP99Ms:     8.2,
		CPUSeries:           []float64{6, 6, 5, 5, 4, 4, 4, 3, 3, 3, 3, 3},
		Error5xxPct:         0.04,
		Error5xxDelta:       0.01,
		Error5xxCount:       19,
		Error5xxSeries:      []float64{1, 1, 2, 1, 1, 1, 2, 1, 3, 1, 2, 2},
		Quotas: []QuotaItem{
			{Service: "Workers", TabTarget: 1, Used: 62_000, Limit: 100_000, UsedText: "62.0K", LimitText: "100K req"},
			{Service: "Pages Builds", TabTarget: 2, Used: 240, Limit: 500, UsedText: "240", LimitText: "500 builds"},
			{Service: "Pages Functions", TabTarget: 2, Used: 11_000, Limit: 100_000, UsedText: "11.0K", LimitText: "100K req"},
			{Service: "D1 Rows Read", TabTarget: 3, Used: 3_950_000, Limit: 5_000_000, UsedText: "3.9M", LimitText: "5M rows"},
			{Service: "D1 Storage", TabTarget: 3, Used: 2_100_000_000, Limit: 5 * 1024 * 1024 * 1024, UsedText: "2.1 GB", LimitText: "5 GB"},
			{Service: "R2 Storage", TabTarget: 4, Used: 4_200_000_000, Limit: 10 * 1024 * 1024 * 1024, UsedText: "4.2 GB", LimitText: "10 GB"},
			{Service: "R2 Operations", TabTarget: 4, Used: 340_000, Limit: 1_000_000, UsedText: "340K", LimitText: "1M ops"},
			{Service: "Custom Domains", TabTarget: 5, Used: 3, Limit: 100, UsedText: "3", LimitText: "100 domains"},
		},
		HourlyRequests: []float64{
			18_000, 20_000, 22_000, 26_000, 30_000, 34_000, 38_000, 42_000,
			40_000, 36_000, 32_000, 30_000, 33_000, 37_000, 41_000, 39_000,
			35_000, 31_000, 28_000, 30_000, 34_000, 38_000, 36_000, 35_000,
		},
		PeakReq:  41_200,
		PeakHour: "13:08",
		AvgReq:   33_500,
		NowReq:   36_900,
		TopDomains: []DomainStat{
			{Name: "api.example.my.id", Status: "active", Requests: 21_400, SharePct: 44},
			{Name: "www.example.my.id", Status: "active", Requests: 12_900, SharePct: 27},
			{Name: "cdn.example.my.id", Status: "active", Requests: 8_700, SharePct: 18},
		},
		Events: []EventItem{
			{Time: "16:42:07", Level: "WARN", Message: "D1 rows read crossed 75% of daily free quota"},
			{Time: "16:40:51", Level: "INFO", Message: "Pages deploy www.example.my.id build #240 OK"},
			{Time: "16:38:13", Level: "INFO", Message: "R2 bucket assets-prod lifecycle rule applied"},
			{Time: "16:35:02", Level: "ERR", Message: "5xx spike on Worker api-gateway (0.9% for 40s)"},
		},
	}
}
