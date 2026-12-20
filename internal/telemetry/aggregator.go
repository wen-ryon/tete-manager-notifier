package telemetry

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wen-ryon/tete-manager-notifier/internal/db"
)

const (
	ProtocolVersion        = 1
	maxPowerIntegrateGap   = 30 * time.Second
	tripRestartGraceWindow = 120 * time.Second
	trendSampleInterval    = 2 * time.Second
	maxRawTrendSamples     = 4096
	maxExportTrendPoints   = 72
)

// AnchorProvider 抽象数据库查询，方便单元测试与解耦
type AnchorProvider interface {
	GetActiveDriveAnchor(carID int) (*db.ActiveDriveAnchor, error)
	GetLastChargeUnitPrice(carID int) (*float64, error)
	GetCarEfficiencyWhKM(carID int) (*float64, error)
	GetDriveTrendSamples(driveID uint) ([]db.DriveTrendSample, error)
}

// DBAnchorProvider 基于 internal/db 的默认实现
type DBAnchorProvider struct{}

func (DBAnchorProvider) GetActiveDriveAnchor(carID int) (*db.ActiveDriveAnchor, error) {
	return db.GetActiveDriveAnchor(carID)
}

func (DBAnchorProvider) GetLastChargeUnitPrice(carID int) (*float64, error) {
	return db.GetLastChargeUnitPrice(carID)
}

func (DBAnchorProvider) GetCarEfficiencyWhKM(carID int) (*float64, error) {
	return db.GetCarEfficiencyWhKM(carID)
}

func (DBAnchorProvider) GetDriveTrendSamples(driveID uint) ([]db.DriveTrendSample, error) {
	return db.GetDriveTrendSamples(driveID)
}

// Snapshot 是对外推送与查询的完整实时遥测快照
type Snapshot struct {
	ProtocolVersion      int          `json:"protocol_version"`
	CarID                int          `json:"car_id"`
	CarName              string       `json:"car_name"`
	State                string       `json:"state"`
	UpdatedAtMs          int64        `json:"updated_at_ms"`
	RatedConsumptionWhKM *float64     `json:"rated_consumption_wh_km,omitempty"`
	Realtime             RealtimeData `json:"realtime"`
	Trip                 TripData     `json:"trip"`
	TPMS                 TPMSData     `json:"tpms"`
	UnitPrice            *float64     `json:"unit_price,omitempty"`
}

// RealtimeData 表示车辆当前瞬时遥测状态
type RealtimeData struct {
	SpeedKMH               *float64 `json:"speed_kmh"`
	PowerKW                *float64 `json:"power_kw"`
	InstantConsumptionWhKM *float64 `json:"instant_consumption_wh_km,omitempty"`
	HeadingDeg             *float64 `json:"heading_deg"`
	ShiftState         string   `json:"shift_state"`
	BatteryLevel       *float64 `json:"battery_level"`
	UsableBatteryLevel *float64 `json:"usable_battery_level"`
	IdealRangeKM       *float64 `json:"ideal_range_km"`
	RatedRangeKM       *float64 `json:"rated_range_km"`
	EstRangeKM         *float64 `json:"est_range_km"`
	OdometerKM         *float64 `json:"odometer_km"`
	InsideTempC        *float64 `json:"inside_temp_c"`
	OutsideTempC       *float64 `json:"outside_temp_c"`
	ChargingState      string   `json:"charging_state"`
	Locked             *bool    `json:"locked"`
	IsUserPresent      *bool    `json:"is_user_present"`
}

// TPMSData 表示四轮胎压（单位：bar）
type TPMSData struct {
	FL          *float64 `json:"fl"`
	FR          *float64 `json:"fr"`
	RL          *float64 `json:"rl"`
	RR          *float64 `json:"rr"`
	UpdatedAtMs int64    `json:"updated_at_ms"`
}

// TripData 表示当前（或刚刚结束的最近一段）行程统计
type TripData struct {
	Active             bool     `json:"active"`
	DriveID            uint     `json:"drive_id,omitempty"`
	StartedAtMs        int64    `json:"started_at_ms,omitempty"`
	EndedAtMs          int64    `json:"ended_at_ms,omitempty"`
	DurationSec        int64    `json:"duration_sec"`
	DistanceKM         float64  `json:"distance_km"`
	StartOdometerKM    *float64 `json:"start_odometer_km,omitempty"`
	StartBatteryLevel  *float64 `json:"start_battery_level,omitempty"`
	BatteryDeltaPct    *float64 `json:"battery_delta_pct,omitempty"`
	StartRangeKM       *float64 `json:"start_range_km,omitempty"`
	RangeDeltaKM       *float64 `json:"range_delta_km,omitempty"`
	AvgSpeedKMH        float64  `json:"avg_speed_kmh"`
	MaxSpeedKMH        float64  `json:"max_speed_kmh"`
	UsedKWh            float64  `json:"used_kwh"`
	RecoveredKWh       float64  `json:"recovered_kwh"`
	NetKWh             float64  `json:"net_kwh"`
	RecoveryRatePct    *float64 `json:"recovery_rate_pct,omitempty"`
	AvgConsumptionWhKM *float64 `json:"avg_consumption_wh_km,omitempty"`
	EstimatedCost      *float64 `json:"estimated_cost,omitempty"`
	RangeEfficiencyPct *float64  `json:"range_efficiency_pct,omitempty"`
	ActualReachableKM  *float64  `json:"actual_reachable_km,omitempty"`
	SpeedSeries        []float64 `json:"speed_series,omitempty"`
	PowerSeries        []float64 `json:"power_series,omitempty"`
}

// ExtraMQTTTopics 返回遥测模式需要额外订阅的 TeslaMate MQTT 主题后缀
func ExtraMQTTTopics() []string {
	return []string{
		"speed",
		"power",
		"heading",
		"odometer",
		"usable_battery_level",
		"rated_battery_range_km",
		"est_battery_range_km",
		"inside_temp",
		"outside_temp",
		"tpms_pressure_fl",
		"tpms_pressure_fr",
		"tpms_pressure_rl",
		"tpms_pressure_rr",
	}
}

type tripSample struct {
	speedKMH float64
	powerKW  float64
}

type tripRuntime struct {
	active          bool
	driveID         uint
	startedAt       time.Time
	endedAt         time.Time
	startOdometerKM *float64
	startBatteryPct *float64
	startRangeKM    *float64
	maxSpeedKMH     float64
	usedKWh         float64
	recoveredKWh    float64
	lastPowerKW     *float64
	lastPowerAt     time.Time
	samples         []tripSample
	lastSampleAt    time.Time
}

// Aggregator 聚合 MQTT 瞬时数据与数据库行程锚点，供 HTTP/WS 推送
type Aggregator struct {
	mu              sync.RWMutex
	carID           int
	carName         string
	state           string
	updatedAt       time.Time
	realtime        RealtimeData
	tpms            TPMSData
	trip            tripRuntime
	configUnitPrice      float64
	dbUnitPrice          *float64
	ratedConsumptionWhKM *float64
	provider             AnchorProvider
	nowFn           func() time.Time
	onDirty         func()
}

// NewAggregator 创建实时遥测聚合器
func NewAggregator(carID int, configUnitPrice float64, provider AnchorProvider) *Aggregator {
	return &Aggregator{
		carID:           carID,
		carName:         "我的 Tesla",
		configUnitPrice: configUnitPrice,
		provider:        provider,
		nowFn:           time.Now,
	}
}

// SetOnDirty 注册数据更新回调，用于触发推送节流器
func (a *Aggregator) SetOnDirty(fn func()) {
	a.mu.Lock()
	a.onDirty = fn
	a.mu.Unlock()
}

// SetCarName 更新车辆显示名称
func (a *Aggregator) SetCarName(name string) {
	if strings.TrimSpace(name) == "" {
		return
	}
	a.mu.Lock()
	a.carName = strings.TrimSpace(name)
	cb := a.onDirty
	a.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// BootstrapFromDB 在启动或重连时从 TeslaMate 数据库拉取活跃行程锚点、最近充电单价与车型基准能耗
func (a *Aggregator) BootstrapFromDB() {
	if a.provider == nil {
		return
	}
	if eff, err := a.provider.GetCarEfficiencyWhKM(a.carID); err == nil && eff != nil && *eff > 0 {
		v := roundTo(*eff, 1)
		a.mu.Lock()
		a.ratedConsumptionWhKM = &v
		a.mu.Unlock()
	}
	if a.configUnitPrice <= 0 {
		if price, err := a.provider.GetLastChargeUnitPrice(a.carID); err == nil && price != nil && *price > 0 {
			a.mu.Lock()
			a.dbUnitPrice = cloneFloatPtr(price)
			a.mu.Unlock()
		}
	}
	a.SyncActiveDriveFromDB()
}

// SyncActiveDriveFromDB 尝试从数据库对齐当前未结束的行程起点
func (a *Aggregator) SyncActiveDriveFromDB() {
	if a.provider == nil {
		return
	}
	anchor, err := a.provider.GetActiveDriveAnchor(a.carID)
	if err != nil || anchor == nil {
		return
	}

	a.mu.Lock()
	now := a.nowFn()
	// 如果当前没有活跃行程，或数据库返回了同一个/更新的活跃行程，则用数据库起点校准
	if !a.trip.active || a.trip.driveID == 0 || a.trip.driveID == anchor.DriveID {
		if !a.trip.active {
			a.trip = tripRuntime{
				active:    true,
				startedAt: anchor.StartDate,
			}
		}
		a.trip.driveID = anchor.DriveID
		if !anchor.StartDate.IsZero() {
			a.trip.startedAt = anchor.StartDate
		}
		if anchor.StartOdometerKM != nil {
			a.trip.startOdometerKM = cloneFloatPtr(anchor.StartOdometerKM)
		}
		if anchor.StartSOC != nil {
			a.trip.startBatteryPct = cloneFloatPtr(anchor.StartSOC)
		}
		if anchor.StartIdealKM != nil {
			a.trip.startRangeKM = cloneFloatPtr(anchor.StartIdealKM)
		} else if anchor.StartRatedKM != nil {
			a.trip.startRangeKM = cloneFloatPtr(anchor.StartRatedKM)
		}
		if anchor.MaxSpeedKMH != nil && *anchor.MaxSpeedKMH > a.trip.maxSpeedKMH {
			a.trip.maxSpeedKMH = *anchor.MaxSpeedKMH
		}
		a.updatedAt = now
	}
	needTrendBackfill := a.trip.active && a.trip.driveID == anchor.DriveID && len(a.trip.samples) == 0 && anchor.DriveID > 0
	cb := a.onDirty
	a.mu.Unlock()

	if needTrendBackfill {
		if rows, err := a.provider.GetDriveTrendSamples(anchor.DriveID); err == nil && len(rows) > 0 {
			a.mu.Lock()
			if a.trip.active && a.trip.driveID == anchor.DriveID && len(a.trip.samples) == 0 {
				a.trip.samples = make([]tripSample, 0, len(rows))
				for _, r := range rows {
					a.trip.samples = append(a.trip.samples, tripSample{
						speedKMH: r.SpeedKMH,
						powerKW:  r.PowerKW,
					})
				}
				compactTripSamples(&a.trip.samples)
			}
			a.mu.Unlock()
		}
	}

	if cb != nil {
		cb()
	}
}

// RefreshUnitPriceFromDB 在充电完成后刷新电价缓存
func (a *Aggregator) RefreshUnitPriceFromDB() {
	if a.provider == nil || a.configUnitPrice > 0 {
		return
	}
	if price, err := a.provider.GetLastChargeUnitPrice(a.carID); err == nil && price != nil && *price > 0 {
		a.mu.Lock()
		a.dbUnitPrice = cloneFloatPtr(price)
		cb := a.onDirty
		a.mu.Unlock()
		if cb != nil {
			cb()
		}
	}
}

// HandleMQTTMessage 处理单条 TeslaMate MQTT 消息
func (a *Aggregator) HandleMQTTMessage(topic, payload string) {
	key := topic
	if idx := strings.LastIndex(topic, "/"); idx >= 0 {
		key = topic[idx+1:]
	}
	payload = strings.TrimSpace(payload)

	a.mu.Lock()
	now := a.nowFn()
	changed := false
	needAsyncAnchor := false

	switch key {
	case "state":
		if a.state != payload {
			a.state = payload
			changed = true
		}
		if payload == "driving" {
			needAsyncAnchor = a.ensureTripActiveLocked(now)
		} else if a.trip.active && (payload == "online" || payload == "asleep" || payload == "charging" || payload == "suspended" || payload == "offline") {
			if a.realtime.ShiftState == "" || a.realtime.ShiftState == "P" {
				a.finishTripLocked(now)
				changed = true
			}
		}

	case "shift_state":
		if a.realtime.ShiftState != payload {
			a.realtime.ShiftState = payload
			changed = true
		}
		if payload == "D" || payload == "R" || payload == "N" {
			needAsyncAnchor = a.ensureTripActiveLocked(now)
		} else if (payload == "P" || payload == "") && a.trip.active && a.state != "driving" {
			a.finishTripLocked(now)
			changed = true
		}

	case "speed":
		if v, ok := parseOptionalFloat(payload); ok {
			a.realtime.SpeedKMH = v
			changed = true
			if a.trip.active {
				if v != nil && *v > 0 && *v > a.trip.maxSpeedKMH {
					a.trip.maxSpeedKMH = *v
				}
				a.recordTripSampleLocked(now)
			}
		}

	case "power":
		if v, ok := parseOptionalFloat(payload); ok {
			if a.trip.active {
				a.integratePowerLocked(now)
			}
			a.realtime.PowerKW = v
			if a.trip.active {
				a.trip.lastPowerKW = cloneFloatPtr(v)
				a.trip.lastPowerAt = now
				a.recordTripSampleLocked(now)
			}
			changed = true
		}

	case "heading":
		if v, ok := parseOptionalFloat(payload); ok {
			a.realtime.HeadingDeg = v
			changed = true
		}

	case "odometer":
		if v, ok := parseOptionalFloat(payload); ok {
			a.realtime.OdometerKM = v
			if a.trip.active && a.trip.startOdometerKM == nil && v != nil {
				a.trip.startOdometerKM = cloneFloatPtr(v)
			}
			changed = true
		}

	case "battery_level":
		if v, ok := parseOptionalFloat(payload); ok {
			a.realtime.BatteryLevel = v
			if a.trip.active && a.trip.startBatteryPct == nil && v != nil {
				a.trip.startBatteryPct = cloneFloatPtr(v)
			}
			changed = true
		}

	case "usable_battery_level":
		if v, ok := parseOptionalFloat(payload); ok {
			a.realtime.UsableBatteryLevel = v
			if a.trip.active && a.trip.startBatteryPct == nil && v != nil {
				a.trip.startBatteryPct = cloneFloatPtr(v)
			}
			changed = true
		}

	case "ideal_battery_range_km":
		if v, ok := parseOptionalFloat(payload); ok {
			a.realtime.IdealRangeKM = v
			if a.trip.active && a.trip.startRangeKM == nil && v != nil {
				a.trip.startRangeKM = cloneFloatPtr(v)
			}
			changed = true
		}

	case "rated_battery_range_km":
		if v, ok := parseOptionalFloat(payload); ok {
			a.realtime.RatedRangeKM = v
			if a.trip.active && a.trip.startRangeKM == nil && a.realtime.IdealRangeKM == nil && v != nil {
				a.trip.startRangeKM = cloneFloatPtr(v)
			}
			changed = true
		}

	case "est_battery_range_km":
		if v, ok := parseOptionalFloat(payload); ok {
			a.realtime.EstRangeKM = v
			changed = true
		}

	case "inside_temp":
		if v, ok := parseOptionalFloat(payload); ok {
			a.realtime.InsideTempC = v
			changed = true
		}

	case "outside_temp":
		if v, ok := parseOptionalFloat(payload); ok {
			a.realtime.OutsideTempC = v
			changed = true
		}

	case "charging_state":
		if a.realtime.ChargingState != payload {
			a.realtime.ChargingState = payload
			changed = true
		}

	case "locked":
		if v, ok := parseOptionalBool(payload); ok {
			a.realtime.Locked = v
			changed = true
		}

	case "is_user_present":
		if v, ok := parseOptionalBool(payload); ok {
			a.realtime.IsUserPresent = v
			changed = true
		}

	case "tpms_pressure_fl":
		if v, ok := parseOptionalFloat(payload); ok {
			a.tpms.FL = v
			a.tpms.UpdatedAtMs = now.UnixMilli()
			changed = true
		}

	case "tpms_pressure_fr":
		if v, ok := parseOptionalFloat(payload); ok {
			a.tpms.FR = v
			a.tpms.UpdatedAtMs = now.UnixMilli()
			changed = true
		}

	case "tpms_pressure_rl":
		if v, ok := parseOptionalFloat(payload); ok {
			a.tpms.RL = v
			a.tpms.UpdatedAtMs = now.UnixMilli()
			changed = true
		}

	case "tpms_pressure_rr":
		if v, ok := parseOptionalFloat(payload); ok {
			a.tpms.RR = v
			a.tpms.UpdatedAtMs = now.UnixMilli()
			changed = true
		}
	}

	if changed {
		a.updatedAt = now
	}
	cb := a.onDirty
	a.mu.Unlock()

	if needAsyncAnchor && a.provider != nil {
		go func() {
			time.Sleep(1500 * time.Millisecond)
			a.SyncActiveDriveFromDB()
		}()
	}

	if changed && cb != nil {
		cb()
	}
}

// IsTripActive 返回当前是否处于行驶中
func (a *Aggregator) IsTripActive() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.trip.active
}

// Snapshot 返回当前完整快照（实时计算时长、能耗与效率）
func (a *Aggregator) Snapshot() Snapshot {
	a.mu.RLock()
	defer a.mu.RUnlock()

	now := a.nowFn()
	updatedAt := a.updatedAt
	if updatedAt.IsZero() {
		updatedAt = now
	}

	unitPrice := a.effectiveUnitPriceLocked()

	var instantWhKM *float64
	if a.realtime.PowerKW != nil && a.realtime.SpeedKMH != nil && *a.realtime.SpeedKMH >= 5.0 {
		v := roundTo((*a.realtime.PowerKW*1000.0)/(*a.realtime.SpeedKMH), 1)
		instantWhKM = &v
	}

	snap := Snapshot{
		ProtocolVersion:      ProtocolVersion,
		CarID:                a.carID,
		CarName:              a.carName,
		State:                a.state,
		UpdatedAtMs:          updatedAt.UnixMilli(),
		RatedConsumptionWhKM: cloneFloatPtr(a.ratedConsumptionWhKM),
		Realtime: RealtimeData{
			SpeedKMH:               cloneFloatPtr(a.realtime.SpeedKMH),
			PowerKW:                cloneFloatPtr(a.realtime.PowerKW),
			InstantConsumptionWhKM: instantWhKM,
			HeadingDeg:             cloneFloatPtr(a.realtime.HeadingDeg),
			ShiftState:         a.realtime.ShiftState,
			BatteryLevel:       cloneFloatPtr(a.realtime.BatteryLevel),
			UsableBatteryLevel: cloneFloatPtr(a.realtime.UsableBatteryLevel),
			IdealRangeKM:       cloneFloatPtr(a.realtime.IdealRangeKM),
			RatedRangeKM:       cloneFloatPtr(a.realtime.RatedRangeKM),
			EstRangeKM:         cloneFloatPtr(a.realtime.EstRangeKM),
			OdometerKM:         cloneFloatPtr(a.realtime.OdometerKM),
			InsideTempC:        cloneFloatPtr(a.realtime.InsideTempC),
			OutsideTempC:       cloneFloatPtr(a.realtime.OutsideTempC),
			ChargingState:      a.realtime.ChargingState,
			Locked:             cloneBoolPtr(a.realtime.Locked),
			IsUserPresent:      cloneBoolPtr(a.realtime.IsUserPresent),
		},
		TPMS: TPMSData{
			FL:          cloneFloatPtr(a.tpms.FL),
			FR:          cloneFloatPtr(a.tpms.FR),
			RL:          cloneFloatPtr(a.tpms.RL),
			RR:          cloneFloatPtr(a.tpms.RR),
			UpdatedAtMs: a.tpms.UpdatedAtMs,
		},
		UnitPrice: cloneFloatPtr(unitPrice),
		Trip:      a.buildTripSnapshotLocked(now, unitPrice),
	}
	return snap
}

func (a *Aggregator) ensureTripActiveLocked(now time.Time) bool {
	if a.trip.active {
		return false
	}
	// 短暂挂 P 又立刻切回 D 时（如挪车/等红灯），延续同一段行程
	if !a.trip.endedAt.IsZero() && now.Sub(a.trip.endedAt) <= tripRestartGraceWindow {
		a.trip.active = true
		a.trip.endedAt = time.Time{}
		a.trip.lastPowerAt = now
		a.trip.lastPowerKW = cloneFloatPtr(a.realtime.PowerKW)
		return false
	}

	startSOC := a.currentSOCLocked()
	startRange := a.currentRangeLocked()
	var maxSpeed float64
	if a.realtime.SpeedKMH != nil && *a.realtime.SpeedKMH > 0 {
		maxSpeed = *a.realtime.SpeedKMH
	}
	a.trip = tripRuntime{
		active:          true,
		startedAt:       now,
		startOdometerKM: cloneFloatPtr(a.realtime.OdometerKM),
		startBatteryPct: cloneFloatPtr(startSOC),
		startRangeKM:    cloneFloatPtr(startRange),
		maxSpeedKMH:     maxSpeed,
		lastPowerKW:     cloneFloatPtr(a.realtime.PowerKW),
		lastPowerAt:     now,
	}
	return true
}

func (a *Aggregator) finishTripLocked(now time.Time) {
	if !a.trip.active {
		return
	}
	a.integratePowerLocked(now)
	a.trip.active = false
	a.trip.endedAt = now
}

func (a *Aggregator) integratePowerLocked(now time.Time) {
	if !a.trip.active || a.trip.lastPowerKW == nil || a.trip.lastPowerAt.IsZero() {
		return
	}
	dt := now.Sub(a.trip.lastPowerAt)
	if dt <= 0 {
		return
	}
	if dt > maxPowerIntegrateGap {
		dt = maxPowerIntegrateGap
	}
	hours := dt.Seconds() / 3600.0
	kw := *a.trip.lastPowerKW
	if kw > 0 {
		a.trip.usedKWh += kw * hours
	} else if kw < 0 {
		a.trip.recoveredKWh += (-kw) * hours
	}
	a.trip.lastPowerAt = now
}

func (a *Aggregator) buildTripSnapshotLocked(now time.Time, unitPrice *float64) TripData {
	if a.trip.startedAt.IsZero() {
		return TripData{}
	}

	endRef := now
	if !a.trip.active && !a.trip.endedAt.IsZero() {
		endRef = a.trip.endedAt
	}
	durationSec := int64(endRef.Sub(a.trip.startedAt).Seconds())
	if durationSec < 0 {
		durationSec = 0
	}

	var distanceKM float64
	if a.trip.startOdometerKM != nil && a.realtime.OdometerKM != nil {
		diff := *a.realtime.OdometerKM - *a.trip.startOdometerKM
		if diff > 0 {
			distanceKM = roundTo(diff, 2)
		}
	}

	var avgSpeed float64
	if durationSec > 0 && distanceKM > 0 {
		avgSpeed = roundTo(distanceKM/(float64(durationSec)/3600.0), 1)
	}

	// 计算包含当前待积分时间段的瞬时电量估算（不修改底层状态）
	usedKWh := a.trip.usedKWh
	recoveredKWh := a.trip.recoveredKWh
	if a.trip.active && a.trip.lastPowerKW != nil && !a.trip.lastPowerAt.IsZero() {
		dt := now.Sub(a.trip.lastPowerAt)
		if dt > 0 {
			if dt > maxPowerIntegrateGap {
				dt = maxPowerIntegrateGap
			}
			hours := dt.Seconds() / 3600.0
			kw := *a.trip.lastPowerKW
			if kw > 0 {
				usedKWh += kw * hours
			} else if kw < 0 {
				recoveredKWh += (-kw) * hours
			}
		}
	}
	netKWh := usedKWh - recoveredKWh
	if netKWh < 0 {
		netKWh = 0
	}

	td := TripData{
		Active:            a.trip.active,
		DriveID:           a.trip.driveID,
		StartedAtMs:       a.trip.startedAt.UnixMilli(),
		DurationSec:       durationSec,
		DistanceKM:        distanceKM,
		StartOdometerKM:   cloneFloatPtr(a.trip.startOdometerKM),
		StartBatteryLevel: cloneFloatPtr(a.trip.startBatteryPct),
		StartRangeKM:      cloneFloatPtr(a.trip.startRangeKM),
		AvgSpeedKMH:       avgSpeed,
		MaxSpeedKMH:       roundTo(a.trip.maxSpeedKMH, 1),
		UsedKWh:           roundTo(usedKWh, 3),
		RecoveredKWh:      roundTo(recoveredKWh, 3),
		NetKWh:            roundTo(netKWh, 3),
	}
	if !a.trip.endedAt.IsZero() {
		td.EndedAtMs = a.trip.endedAt.UnixMilli()
	}

	if curSOC := a.currentSOCLocked(); a.trip.startBatteryPct != nil && curSOC != nil {
		delta := roundTo(*curSOC-*a.trip.startBatteryPct, 1)
		td.BatteryDeltaPct = &delta
	}

	curRange := a.currentRangeLocked()
	if a.trip.startRangeKM != nil && curRange != nil {
		delta := roundTo(*curRange-*a.trip.startRangeKM, 1)
		td.RangeDeltaKM = &delta
		consumedRange := *a.trip.startRangeKM - *curRange
		if consumedRange >= 0.2 && distanceKM >= 0.2 {
			eff := roundTo((distanceKM/consumedRange)*100.0, 1)
			td.RangeEfficiencyPct = &eff
			if *curRange > 0 && eff > 0 {
				reachable := roundTo(*curRange*(eff/100.0), 1)
				td.ActualReachableKM = &reachable
			}
		}
	}

	if usedKWh > 0.001 {
		rate := roundTo((recoveredKWh/usedKWh)*100.0, 1)
		td.RecoveryRatePct = &rate
	}
	if distanceKM >= 0.1 && netKWh > 0 {
		whPerKM := roundTo((netKWh*1000.0)/distanceKM, 1)
		td.AvgConsumptionWhKM = &whPerKM
	}
	if unitPrice != nil && *unitPrice > 0 && netKWh > 0 {
		cost := roundTo(netKWh*(*unitPrice), 2)
		td.EstimatedCost = &cost
	}
	if len(a.trip.samples) > 0 {
		td.SpeedSeries, td.PowerSeries = downsampleTripSamples(a.trip.samples, maxExportTrendPoints)
	}

	return td
}

func (a *Aggregator) recordTripSampleLocked(now time.Time) {
	if !a.trip.active {
		return
	}
	var speed, power float64
	if a.realtime.SpeedKMH != nil && *a.realtime.SpeedKMH > 0 {
		speed = *a.realtime.SpeedKMH
	}
	if a.realtime.PowerKW != nil {
		power = *a.realtime.PowerKW
	}
	sample := tripSample{speedKMH: speed, powerKW: power}
	if len(a.trip.samples) > 0 && !a.trip.lastSampleAt.IsZero() && now.Sub(a.trip.lastSampleAt) < trendSampleInterval {
		a.trip.samples[len(a.trip.samples)-1] = sample
		return
	}
	a.trip.samples = append(a.trip.samples, sample)
	a.trip.lastSampleAt = now
	compactTripSamples(&a.trip.samples)
}

func compactTripSamples(samples *[]tripSample) {
	for len(*samples) > maxRawTrendSamples {
		src := *samples
		dst := make([]tripSample, 0, len(src)/2+1)
		for i := 0; i < len(src); i += 2 {
			if i+1 >= len(src) {
				dst = append(dst, src[i])
				break
			}
			a, b := src[i], src[i+1]
			p := a.powerKW
			if math.Abs(b.powerKW) > math.Abs(p) {
				p = b.powerKW
			}
			dst = append(dst, tripSample{
				speedKMH: (a.speedKMH + b.speedKMH) / 2.0,
				powerKW:  p,
			})
		}
		*samples = dst
	}
}

func downsampleTripSamples(samples []tripSample, maxPoints int) ([]float64, []float64) {
	n := len(samples)
	if n == 0 || maxPoints <= 0 {
		return nil, nil
	}
	if n <= maxPoints {
		speeds := make([]float64, n)
		powers := make([]float64, n)
		for i, s := range samples {
			speeds[i] = roundTo(s.speedKMH, 1)
			powers[i] = roundTo(s.powerKW, 1)
		}
		return speeds, powers
	}

	speeds := make([]float64, maxPoints)
	powers := make([]float64, maxPoints)
	for i := 0; i < maxPoints; i++ {
		if i == maxPoints-1 {
			last := samples[n-1]
			speeds[i] = roundTo(last.speedKMH, 1)
			powers[i] = roundTo(last.powerKW, 1)
			break
		}
		start := (i * n) / maxPoints
		end := ((i + 1) * n) / maxPoints
		if end <= start {
			end = start + 1
		}
		if end > n {
			end = n
		}
		var sumSpeed float64
		peakPower := samples[start].powerKW
		for j := start; j < end; j++ {
			sumSpeed += samples[j].speedKMH
			if math.Abs(samples[j].powerKW) > math.Abs(peakPower) {
				peakPower = samples[j].powerKW
			}
		}
		speeds[i] = roundTo(sumSpeed/float64(end-start), 1)
		powers[i] = roundTo(peakPower, 1)
	}
	return speeds, powers
}

func (a *Aggregator) currentSOCLocked() *float64 {
	if a.realtime.UsableBatteryLevel != nil {
		return a.realtime.UsableBatteryLevel
	}
	return a.realtime.BatteryLevel
}

func (a *Aggregator) currentRangeLocked() *float64 {
	if a.realtime.IdealRangeKM != nil {
		return a.realtime.IdealRangeKM
	}
	return a.realtime.RatedRangeKM
}

func (a *Aggregator) effectiveUnitPriceLocked() *float64 {
	if a.configUnitPrice > 0 {
		v := a.configUnitPrice
		return &v
	}
	return a.dbUnitPrice
}

func parseOptionalFloat(payload string) (*float64, bool) {
	if payload == "" || strings.EqualFold(payload, "null") || strings.EqualFold(payload, "none") {
		return nil, true
	}
	v, err := strconv.ParseFloat(payload, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil, false
	}
	return &v, true
}

func parseOptionalBool(payload string) (*bool, bool) {
	switch strings.ToLower(payload) {
	case "true", "1":
		v := true
		return &v, true
	case "false", "0":
		v := false
		return &v, true
	case "", "null", "none":
		return nil, true
	default:
		return nil, false
	}
}

func cloneFloatPtr(v *float64) *float64 {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func cloneBoolPtr(v *bool) *bool {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func roundTo(val float64, decimals int) float64 {
	pow := math.Pow(10, float64(decimals))
	return math.Round(val*pow) / pow
}
