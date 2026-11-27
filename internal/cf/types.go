package cf

import "time"

type Period string

const (
	Period24h   Period = "last 24h"
	PeriodCycle Period = "billing cycle"
)

type QuotaItem struct {
	Service   string
	TabTarget int
	Used      float64
	Limit     float64
	UsedText  string
	LimitText string
}

func (q QuotaItem) Percent() int {
	if q.Limit <= 0 {
		return 0
	}
	pct := int((q.Used / q.Limit) * 100)
	if pct > 100 {
		return 100
	}
	return pct
}

func (q QuotaItem) IsWarn() bool {
	return q.Percent() >= 75
}

type DomainStat struct {
	Name     string
	Status   string
	Requests int64
	SharePct int
}

type EventItem struct {
	Time    string
	Level   string // INFO, WARN, ERR
	Message string
}

type D1Database struct {
	Name      string
	UUID      string
	SizeBytes int64
}

type R2Bucket struct {
	Name      string
	CreatedAt string
}

type PagesProject struct {
	Name        string
	Subdomain   string
	LastDeploy  string
	DeployState string
}

type Snapshot struct {
	AccountName string
	PlanName    string
	FetchedAt   time.Time
	Period      Period

	// KPI Cards
	TotalRequests  int64
	RequestsDelta  float64
	RequestsSeries []float64

	TotalBandwidthBytes int64
	BandwidthDelta      float64
	CacheHitPct         float64
	BandwidthSeries     []float64

	WorkersCPUMs    float64
	WorkersCPUDelta float64
	WorkersCPUP99Ms float64
	CPUSeries       []float64

	Error5xxPct    float64
	Error5xxDelta  float64
	Error5xxCount  int64
	Error5xxSeries []float64

	// Middle panels
	Quotas         []QuotaItem
	HourlyRequests []float64 // 24 buckets
	PeakReq        int64
	PeakHour       string
	AvgReq         int64
	NowReq         int64
	TopDomains     []DomainStat

	// Drill-down details
	D1Databases   []D1Database
	R2Buckets     []R2Bucket
	PagesProjects []PagesProject

	// Footer log
	Events []EventItem
}
