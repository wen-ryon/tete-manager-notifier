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
	ProtocolVersion      = 1
	maxPowerIntegrateGap = 30 * time.Second
	trendSampleInterval  = 2 * time.Second
	maxRawTrendSamples   = 4096
	maxExportTrendPoints = 72
)

// AnchorProvider 抽象数据库查询，方便单元测试与解耦
type AnchorProvider interface {
	GetActiveDriveAnchor(carID int) (*db.ActiveDriveAnchor, error)
	GetLastChargeUnitPrice(carID int) (*float64, error)
	GetLastChargeUnitPriceByFast(carID int, fast bool) (*float64, error)
	GetCarEfficiencyWhKM(carID int) (*float64, error)
	GetDriveTrendSamples(driveID uint) ([]db.DriveTrendSample, error)
	GetLastCompletedDrive(carID int) (*db.CompletedDriveSummary, error)
	GetLatestChargeSummary(carID int) (*db.ChargeProcessSummary, error)
	GetChargePowerSeries(chargeID uint) ([]float64, error)
}

// DBAnchorProvider 基于 internal/db 的默认实现
type DBAnchorProvider struct{}

func (DBAnchorProvider) GetActiveDriveAnchor(carID int) (*db.ActiveDriveAnchor, error) {
	return db.GetActiveDriveAnchor(carID)
}

func (DBAnchorProvider) GetLastChargeUnitPrice(carID int) (*float64, error) {
	return db.GetLastChargeUnitPrice(carID)
}

func (DBAnchorProvider) GetLastChargeUnitPriceByFast(carID int, fast bool) (*float64, error) {
	return db.GetLastChargeUnitPriceByFast(carID, fast)
}

func (DBAnchorProvider) GetCarEfficiencyWhKM(carID int) (*float64, error) {
	return db.GetCarEfficiencyWhKM(carID)
}

func (DBAnchorProvider) GetDriveTrendSamples(driveID uint) ([]db.DriveTrendSample, error) {
	return db.GetDriveTrendSamples(driveID)
}

func (DBAnchorProvider) GetLastCompletedDrive(carID int) (*db.CompletedDriveSummary, error) {
	return db.GetLastCompletedDrive(carID)
}

func (DBAnchorProvider) GetLatestChargeSummary(carID int) (*db.ChargeProcessSummary, error) {
	return db.GetLatestChargeSummary(carID)
}

func (DBAnchorProvider) GetChargePowerSeries(chargeID uint) ([]float64, error) {
	return db.GetChargePowerSeries(chargeID)
}

// Snapshot 是对外推送与查询的完整实时遥测快照
type Snapshot struct {
	ProtocolVersion      int           `json:"protocol_version"`
	CarID                int           `json:"car_id"`
	CarName              string        `json:"car_name"`
	State                string        `json:"state"`
	UpdatedAtMs          int64         `json:"updated_at_ms"`
	RatedConsumptionWhKM *float64      `json:"rated_consumption_wh_km,omitempty"`
	Realtime             RealtimeData  `json:"realtime"`
	Trip                 TripData      `json:"trip"`
	Charging             *ChargingData `json:"charging,omitempty"`
	TPMS                 TPMSData      `json:"tpms"`
	UnitPrice            *float64      `json:"unit_price,omitempty"`
}

// ChargingData 表示当前（或最近一次已完成）的充电会话数据
type ChargingData struct {
	Active              bool      `json:"active"`
	ChargeID            uint      `json:"charge_id,omitempty"`
	StartedAtMs         int64     `json:"started_at_ms,omitempty"`
	EndedAtMs           int64     `json:"ended_at_ms,omitempty"`
	DurationSec         int64     `json:"duration_sec"`
	IsFastCharger       *bool     `json:"is_fast_charger,omitempty"`
	FastChargerType     string    `json:"fast_charger_type,omitempty"`
	ChargerPowerKW      *float64  `json:"charger_power_kw,omitempty"`
	BatteryPowerKW      *float64  `json:"battery_power_kw,omitempty"`
	ChargeEfficiencyPct *float64  `json:"charge_efficiency_pct,omitempty"`
	ChargerVoltageV     *float64  `json:"charger_voltage_v,omitempty"`
	ChargerCurrentA     *float64  `json:"charger_current_a,omitempty"`
	ChargerPhases       *int      `json:"charger_phases,omitempty"`
	EnergyAddedKWh      float64   `json:"energy_added_kwh"`
	EnergyUsedKWh       float64   `json:"energy_used_kwh,omitempty"`
	StartBatteryPct     *float64  `json:"start_battery_level,omitempty"`
	EndBatteryPct       *float64  `json:"end_battery_level,omitempty"`
	ChargeLimitPct      *float64  `json:"charge_limit_soc,omitempty"`
	StartRangeKM        *float64  `json:"start_range_km,omitempty"`
	EndRangeKM          *float64  `json:"end_range_km,omitempty"`
	TimeToFullMin       *int      `json:"time_to_full_min,omitempty"`
	EstTimeToFullMin    *int      `json:"est_time_to_full_min,omitempty"`
	ChargeUnitPrice     *float64  `json:"charge_unit_price,omitempty"`
	EstimatedCost       *float64  `json:"estimated_cost,omitempty"`
	PowerSeries         []float64 `json:"power_series,omitempty"`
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
	StartOdometerKM    *float64  `json:"start_odometer_km,omitempty"`
	StartBatteryLevel  *float64  `json:"start_battery_level,omitempty"`
	EndBatteryLevel    *float64  `json:"end_battery_level,omitempty"`
	BatteryDeltaPct    *float64  `json:"battery_delta_pct,omitempty"`
	StartRangeKM       *float64  `json:"start_range_km,omitempty"`
	EndRangeKM         *float64  `json:"end_range_km,omitempty"`
	RangeDeltaKM       *float64  `json:"range_delta_km,omitempty"`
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
		"charger_power",
		"charger_voltage",
		"charger_actual_current",
		"charger_phases",
		"charge_energy_added",
		"time_to_full_charge",
		"fast_charger_present",
		"fast_charger_type",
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
	fixedDistanceKM *float64
	startOdometerKM *float64
	endOdometerKM   *float64
	startBatteryPct *float64
	endBatteryPct   *float64
	startRangeKM    *float64
	endRangeKM      *float64
	maxSpeedKMH     float64
	usedKWh         float64
	recoveredKWh    float64
	lastPowerKW     *float64
	lastPowerAt     time.Time
	samples         []tripSample
	lastSampleAt    time.Time
}

type chargeRuntime struct {
	active            bool
	chargeID          uint
	startedAt         time.Time
	endedAt           time.Time
	isFastCharger     *bool
	fastChargerType   string
	chargerPowerKW    *float64
	peakPowerKW       float64
	lastPowerKW       *float64
	lastPowerAt       time.Time
	chargerVoltageV   *float64
	chargerCurrentA   *float64
	chargerPhases     *int
	energyAddedKWh    float64
	energyUsedKWh     float64
	startBatteryPct   *float64
	endBatteryPct     *float64
	chargeLimitPct    *float64
	startRangeKM      *float64
	endRangeKM        *float64
	timeToFullMin     *int
	dbCost            *float64
	geofenceUnitPrice *float64
	powerSamples      []float64
	lastSampleAt      time.Time
}

// Aggregator 聚合 MQTT 瞬时数据与数据库行程锚点，供 HTTP/WS 推送
type Aggregator struct {
	mu                   sync.RWMutex
	carID                int
	carName              string
	state                string
	updatedAt            time.Time
	realtime             RealtimeData
	tpms                 TPMSData
	trip                 tripRuntime
	charge               chargeRuntime
	configUnitPrice      float64
	dbUnitPrice          *float64
	dbACUnitPrice        *float64
	dbDCUnitPrice        *float64
	ratedConsumptionWhKM *float64
	provider             AnchorProvider
	nowFn                func() time.Time
	onDirty              func()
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
		a.loadUnitPricesFromDB()
	}
	a.SyncActiveDriveFromDB()
	a.SyncLastCompletedDriveIfEmpty()
	a.SyncLatestChargeFromDB()
}

func (a *Aggregator) loadUnitPricesFromDB() {
	if a.provider == nil {
		return
	}
	overall, _ := a.provider.GetLastChargeUnitPrice(a.carID)
	acPrice, _ := a.provider.GetLastChargeUnitPriceByFast(a.carID, false)
	dcPrice, _ := a.provider.GetLastChargeUnitPriceByFast(a.carID, true)
	a.mu.Lock()
	if overall != nil && *overall > 0 {
		a.dbUnitPrice = cloneFloatPtr(overall)
	}
	if acPrice != nil && *acPrice > 0 {
		a.dbACUnitPrice = cloneFloatPtr(acPrice)
	}
	if dcPrice != nil && *dcPrice > 0 {
		a.dbDCUnitPrice = cloneFloatPtr(dcPrice)
	}
	a.mu.Unlock()
}

// SyncLastCompletedDriveIfEmpty 若当前无进行中行程且内存中尚无历史行程，则加载最近一次已完成行程供发车前展示
func (a *Aggregator) SyncLastCompletedDriveIfEmpty() {
	if a.provider == nil {
		return
	}
	a.mu.RLock()
	alreadyHasTrip := a.trip.active || !a.trip.startedAt.IsZero()
	a.mu.RUnlock()
	if alreadyHasTrip {
		return
	}

	last, err := a.provider.GetLastCompletedDrive(a.carID)
	if err != nil || last == nil || last.StartDate.IsZero() {
		return
	}
	rows, _ := a.provider.GetDriveTrendSamples(last.DriveID)
	samples := make([]tripSample, 0, len(rows))
	var usedKWh, recoveredKWh float64
	for i, r := range rows {
		samples = append(samples, tripSample{speedKMH: r.SpeedKMH, powerKW: r.PowerKW})
		if i > 0 && !r.Date.IsZero() && !rows[i-1].Date.IsZero() {
			dt := r.Date.Sub(rows[i-1].Date)
			if dt > 0 {
				if dt > maxPowerIntegrateGap {
					dt = maxPowerIntegrateGap
				}
				hours := dt.Seconds() / 3600.0
				kw := rows[i-1].PowerKW
				if kw > 0 {
					usedKWh += kw * hours
				} else if kw < 0 {
					recoveredKWh += (-kw) * hours
				}
			}
		}
	}
	compactTripSamples(&samples)

	startRange := last.StartIdealKM
	if startRange == nil {
		startRange = last.StartRatedKM
	}
	endRange := last.EndIdealKM
	if endRange == nil {
		endRange = last.EndRatedKM
	}
	var maxSpeed float64
	if last.MaxSpeedKMH != nil {
		maxSpeed = *last.MaxSpeedKMH
	}
	dist := last.DistanceKM

	a.mu.Lock()
	if !a.trip.active && a.trip.startedAt.IsZero() {
		a.trip = tripRuntime{
			active:          false,
			driveID:         last.DriveID,
			startedAt:       last.StartDate,
			endedAt:         last.EndDate,
			fixedDistanceKM: &dist,
			startOdometerKM: cloneFloatPtr(last.StartOdometerKM),
			endOdometerKM:   cloneFloatPtr(last.EndOdometerKM),
			startBatteryPct: cloneFloatPtr(last.StartSOC),
			endBatteryPct:   cloneFloatPtr(last.EndSOC),
			startRangeKM:    cloneFloatPtr(startRange),
			endRangeKM:      cloneFloatPtr(endRange),
			maxSpeedKMH:     maxSpeed,
			usedKWh:         usedKWh,
			recoveredKWh:    recoveredKWh,
			samples:         samples,
		}
	}
	cb := a.onDirty
	a.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// SyncLatestChargeFromDB 从数据库加载最近一次（进行中或已结束的）充电记录与功率曲线
func (a *Aggregator) SyncLatestChargeFromDB() {
	if a.provider == nil {
		return
	}
	summary, err := a.provider.GetLatestChargeSummary(a.carID)
	if err != nil || summary == nil || summary.StartDate.IsZero() {
		return
	}
	powers, _ := a.provider.GetChargePowerSeries(summary.ChargeID)

	startRange := summary.StartIdealKM
	if startRange == nil {
		startRange = summary.StartRatedKM
	}
	endRange := summary.EndIdealKM
	if endRange == nil {
		endRange = summary.EndRatedKM
	}

	a.mu.Lock()
	if !a.charge.active || a.charge.chargeID == 0 || a.charge.chargeID == summary.ChargeID {
		isActive := summary.EndDate == nil
		if !a.charge.active && isActive {
			a.charge = chargeRuntime{active: true}
		} else if !a.charge.active && !isActive && a.charge.startedAt.IsZero() {
			a.charge = chargeRuntime{active: false}
		}
		if a.charge.chargeID == 0 || a.charge.chargeID == summary.ChargeID || (!a.charge.active && !isActive) {
			a.charge.chargeID = summary.ChargeID
			a.charge.startedAt = summary.StartDate
			if summary.EndDate != nil {
				a.charge.endedAt = *summary.EndDate
				a.charge.active = false
			} else {
				a.charge.endedAt = time.Time{}
				a.charge.active = true
			}
			if summary.EnergyAddedKWh > a.charge.energyAddedKWh || !isActive {
				a.charge.energyAddedKWh = summary.EnergyAddedKWh
			}
			if summary.EnergyUsedKWh > a.charge.energyUsedKWh || !isActive {
				a.charge.energyUsedKWh = summary.EnergyUsedKWh
			}
			if summary.StartBatteryPct != nil {
				a.charge.startBatteryPct = cloneFloatPtr(summary.StartBatteryPct)
			}
			if summary.EndBatteryPct != nil {
				a.charge.endBatteryPct = cloneFloatPtr(summary.EndBatteryPct)
			}
			if startRange != nil {
				a.charge.startRangeKM = cloneFloatPtr(startRange)
			}
			if endRange != nil {
				a.charge.endRangeKM = cloneFloatPtr(endRange)
			}
			if summary.Cost != nil {
				a.charge.dbCost = cloneFloatPtr(summary.Cost)
			}
			if summary.GeofenceUnitPrice != nil && *summary.GeofenceUnitPrice > 0 {
				a.charge.geofenceUnitPrice = cloneFloatPtr(summary.GeofenceUnitPrice)
			}
			if summary.IsFastCharger != nil && a.charge.isFastCharger == nil {
				a.charge.isFastCharger = cloneBoolPtr(summary.IsFastCharger)
			}
			if len(powers) > 0 && len(a.charge.powerSamples) == 0 {
				a.charge.powerSamples = append([]float64(nil), powers...)
				compactFloatSamples(&a.charge.powerSamples)
			}
			for _, pw := range powers {
				if pw > a.charge.peakPowerKW {
					a.charge.peakPowerKW = pw
				}
			}
		}
	}
	cb := a.onDirty
	a.mu.Unlock()
	if cb != nil {
		cb()
	}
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
	// 如果当前没有活跃行程，或数据库出现了新的 driveID，则重建/校准活跃行程起点
	isNewDrive := a.trip.active && a.trip.driveID > 0 && anchor.DriveID > 0 && a.trip.driveID != anchor.DriveID
	if !a.trip.active || isNewDrive {
		a.trip = tripRuntime{
			active:      true,
			startedAt:   anchor.StartDate,
			lastPowerKW: cloneFloatPtr(a.realtime.PowerKW),
			lastPowerAt: now,
		}
	}
	if a.trip.driveID == 0 || a.trip.driveID == anchor.DriveID || isNewDrive {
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
			var usedKWh, recoveredKWh float64
			samples := make([]tripSample, 0, len(rows))
			for i, r := range rows {
				samples = append(samples, tripSample{
					speedKMH: r.SpeedKMH,
					powerKW:  r.PowerKW,
				})
				if i > 0 && !r.Date.IsZero() && !rows[i-1].Date.IsZero() {
					dt := r.Date.Sub(rows[i-1].Date)
					if dt > 0 {
						if dt > maxPowerIntegrateGap {
							dt = maxPowerIntegrateGap
						}
						hours := dt.Seconds() / 3600.0
						kw := rows[i-1].PowerKW
						if kw > 0 {
							usedKWh += kw * hours
						} else if kw < 0 {
							recoveredKWh += (-kw) * hours
						}
					}
				}
			}
			compactTripSamples(&samples)

			a.mu.Lock()
			if a.trip.active && a.trip.driveID == anchor.DriveID && len(a.trip.samples) == 0 {
				a.trip.samples = samples
				if a.trip.usedKWh == 0 && a.trip.recoveredKWh == 0 {
					a.trip.usedKWh = usedKWh
					a.trip.recoveredKWh = recoveredKWh
				}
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
	a.loadUnitPricesFromDB()
	a.mu.RLock()
	cb := a.onDirty
	a.mu.RUnlock()
	if cb != nil {
		cb()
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
	needAsyncChargeSync := false

	switch key {
	case "state":
		if a.state != payload {
			a.state = payload
			changed = true
		}
		if payload == "driving" {
			needAsyncAnchor = a.ensureTripActiveLocked(now)
			if a.charge.active {
				a.finishChargeLocked(now)
			}
		} else {
			if a.trip.active && (payload == "online" || payload == "asleep" || payload == "charging" || payload == "suspended" || payload == "offline") {
				if a.realtime.ShiftState == "" || a.realtime.ShiftState == "P" {
					a.finishTripLocked(now)
					changed = true
				}
			}
			if payload == "charging" {
				if a.ensureChargeActiveLocked(now) {
					needAsyncChargeSync = true
				}
			} else if a.charge.active && (payload == "online" || payload == "asleep" || payload == "suspended" || payload == "offline") {
				if !strings.EqualFold(a.realtime.ChargingState, "Charging") {
					a.finishChargeLocked(now)
					changed = true
				}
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
		if strings.EqualFold(payload, "Charging") {
			if a.ensureChargeActiveLocked(now) {
				needAsyncChargeSync = true
			}
		} else if a.charge.active && (strings.EqualFold(payload, "Complete") || strings.EqualFold(payload, "Disconnected") || strings.EqualFold(payload, "Stopped")) {
			a.finishChargeLocked(now)
			changed = true
		}

	case "fast_charger_present":
		if v, ok := parseOptionalBool(payload); ok {
			a.charge.isFastCharger = v
			changed = true
		}

	case "fast_charger_type":
		if payload == "" || strings.EqualFold(payload, "null") || strings.EqualFold(payload, "none") || strings.EqualFold(payload, "<invalid>") {
			if a.charge.fastChargerType != "" {
				a.charge.fastChargerType = ""
				changed = true
			}
		} else if a.charge.fastChargerType != payload {
			a.charge.fastChargerType = payload
			t := true
			a.charge.isFastCharger = &t
			changed = true
		}

	case "charger_power":
		if v, ok := parseOptionalFloat(payload); ok {
			if a.charge.active {
				a.integrateChargePowerLocked(now)
			}
			a.charge.chargerPowerKW = v
			if a.charge.active && v != nil {
				a.charge.lastPowerKW = cloneFloatPtr(v)
				a.charge.lastPowerAt = now
				if *v > a.charge.peakPowerKW {
					a.charge.peakPowerKW = *v
				}
				a.recordChargeSampleLocked(now, *v)
			}
			changed = true
		}

	case "charger_voltage":
		if v, ok := parseOptionalFloat(payload); ok {
			a.charge.chargerVoltageV = v
			changed = true
		}

	case "charger_actual_current":
		if v, ok := parseOptionalFloat(payload); ok {
			a.charge.chargerCurrentA = v
			changed = true
		}

	case "charger_phases":
		if v, ok := parseOptionalFloat(payload); ok {
			if v != nil {
				ph := int(math.Round(*v))
				a.charge.chargerPhases = &ph
			} else {
				a.charge.chargerPhases = nil
			}
			changed = true
		}

	case "charge_energy_added":
		if v, ok := parseOptionalFloat(payload); ok {
			if v != nil && *v >= 0 {
				a.charge.energyAddedKWh = *v
			}
			changed = true
		}

	case "charge_limit_soc":
		if v, ok := parseOptionalFloat(payload); ok {
			a.charge.chargeLimitPct = v
			changed = true
		}

	case "time_to_full_charge":
		if v, ok := parseOptionalFloat(payload); ok {
			if v != nil && *v >= 0 {
				mins := int(math.Round(*v * 60.0))
				a.charge.timeToFullMin = &mins
			} else {
				a.charge.timeToFullMin = nil
			}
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
			// TeslaMate 写入首条 position 偶发晚于 1.5s，4s 时再校准一次确保起点锚点完整
			time.Sleep(2500 * time.Millisecond)
			a.SyncActiveDriveFromDB()
		}()
	}

	if needAsyncChargeSync && a.provider != nil {
		go func() {
			time.Sleep(2 * time.Second)
			a.SyncLatestChargeFromDB()
			time.Sleep(3 * time.Second)
			a.SyncLatestChargeFromDB()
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

// IsChargeActive 返回当前是否处于充电中
func (a *Aggregator) IsChargeActive() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.charge.active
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
		Charging:  a.buildChargingSnapshotLocked(now, unitPrice),
	}
	return snap
}

func (a *Aggregator) ensureTripActiveLocked(now time.Time) bool {
	if a.trip.active {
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
	if a.realtime.OdometerKM != nil {
		a.trip.endOdometerKM = cloneFloatPtr(a.realtime.OdometerKM)
	}
	if soc := a.currentSOCLocked(); soc != nil {
		a.trip.endBatteryPct = cloneFloatPtr(soc)
	}
	if rng := a.currentRangeLocked(); rng != nil {
		a.trip.endRangeKM = cloneFloatPtr(rng)
	}
}

func (a *Aggregator) ensureChargeActiveLocked(now time.Time) bool {
	if a.charge.active {
		return false
	}
	startSOC := a.currentSOCLocked()
	startRange := a.currentRangeLocked()
	var peakKW float64
	if a.charge.chargerPowerKW != nil && *a.charge.chargerPowerKW > 0 {
		peakKW = *a.charge.chargerPowerKW
	}
	a.charge = chargeRuntime{
		active:          true,
		startedAt:       now,
		isFastCharger:   cloneBoolPtr(a.charge.isFastCharger),
		fastChargerType: a.charge.fastChargerType,
		chargerPowerKW:  cloneFloatPtr(a.charge.chargerPowerKW),
		peakPowerKW:     peakKW,
		lastPowerKW:     cloneFloatPtr(a.charge.chargerPowerKW),
		lastPowerAt:     now,
		chargerVoltageV: cloneFloatPtr(a.charge.chargerVoltageV),
		chargerCurrentA: cloneFloatPtr(a.charge.chargerCurrentA),
		chargerPhases:   cloneIntPtr(a.charge.chargerPhases),
		chargeLimitPct:  cloneFloatPtr(a.charge.chargeLimitPct),
		timeToFullMin:   cloneIntPtr(a.charge.timeToFullMin),
		startBatteryPct: cloneFloatPtr(startSOC),
		startRangeKM:    cloneFloatPtr(startRange),
	}
	return true
}

func (a *Aggregator) finishChargeLocked(now time.Time) {
	if !a.charge.active {
		return
	}
	a.integrateChargePowerLocked(now)
	a.charge.active = false
	a.charge.endedAt = now
	if soc := a.currentSOCLocked(); soc != nil {
		a.charge.endBatteryPct = cloneFloatPtr(soc)
	}
	if rng := a.currentRangeLocked(); rng != nil {
		a.charge.endRangeKM = cloneFloatPtr(rng)
	}
}

func (a *Aggregator) integrateChargePowerLocked(now time.Time) {
	if !a.charge.active || a.charge.lastPowerKW == nil || a.charge.lastPowerAt.IsZero() {
		return
	}
	dt := now.Sub(a.charge.lastPowerAt)
	if dt <= 0 {
		return
	}
	if dt > maxPowerIntegrateGap {
		dt = maxPowerIntegrateGap
	}
	kw := *a.charge.lastPowerKW
	if kw > 0 {
		a.charge.energyUsedKWh += kw * (dt.Seconds() / 3600.0)
	}
	a.charge.lastPowerAt = now
}

func (a *Aggregator) recordChargeSampleLocked(now time.Time, kw float64) {
	if len(a.charge.powerSamples) > 0 && !a.charge.lastSampleAt.IsZero() && now.Sub(a.charge.lastSampleAt) < trendSampleInterval {
		a.charge.powerSamples[len(a.charge.powerSamples)-1] = kw
		return
	}
	a.charge.powerSamples = append(a.charge.powerSamples, kw)
	a.charge.lastSampleAt = now
	compactFloatSamples(&a.charge.powerSamples)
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
	if !a.trip.active && a.trip.fixedDistanceKM != nil && *a.trip.fixedDistanceKM > 0 {
		distanceKM = roundTo(*a.trip.fixedDistanceKM, 2)
	} else {
		endOdo := a.realtime.OdometerKM
		if !a.trip.active && a.trip.endOdometerKM != nil {
			endOdo = a.trip.endOdometerKM
		}
		if a.trip.startOdometerKM != nil && endOdo != nil {
			diff := *endOdo - *a.trip.startOdometerKM
			if diff > 0 {
				distanceKM = roundTo(diff, 2)
			}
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

	endSOC := a.currentSOCLocked()
	if !a.trip.active && a.trip.endBatteryPct != nil {
		endSOC = a.trip.endBatteryPct
	}
	td.EndBatteryLevel = cloneFloatPtr(endSOC)
	if a.trip.startBatteryPct != nil && endSOC != nil {
		delta := roundTo(*endSOC-*a.trip.startBatteryPct, 1)
		td.BatteryDeltaPct = &delta
	}

	endRange := a.currentRangeLocked()
	if !a.trip.active && a.trip.endRangeKM != nil {
		endRange = a.trip.endRangeKM
	}
	td.EndRangeKM = cloneFloatPtr(endRange)
	var consumedRange float64
	hasConsumedRange := false
	if a.trip.startRangeKM != nil && endRange != nil {
		delta := roundTo(*endRange-*a.trip.startRangeKM, 1)
		td.RangeDeltaKM = &delta
		consumedRange = *a.trip.startRangeKM - *endRange
		if consumedRange >= 0.2 && distanceKM >= 0.2 {
			hasConsumedRange = true
			eff := roundTo((distanceKM/consumedRange)*100.0, 1)
			td.RangeEfficiencyPct = &eff
			// 预估可达里程优先使用当前实车剩余续航（若无则使用该次行程结束续航）
			liveRange := a.currentRangeLocked()
			if liveRange == nil {
				liveRange = endRange
			}
			if liveRange != nil && *liveRange > 0 && eff > 0 {
				reachable := roundTo(*liveRange*(eff/100.0), 1)
				td.ActualReachableKM = &reachable
			}
		}
	}

	if usedKWh > 0.001 {
		rate := roundTo((recoveredKWh/usedKWh)*100.0, 1)
		td.RecoveryRatePct = &rate
	}
	// 平均能耗优先按真实表显掉电折算（表显掉电里程 * 额定能耗 / 实际里程），涵盖空调与热管理功耗，
	// 并与真实续航达成率严格对应；缺少车型基准能耗或刚起步未形成有效掉电时回退功率积分。
	realConsumedKWh := 0.0
	if hasConsumedRange && a.ratedConsumptionWhKM != nil && *a.ratedConsumptionWhKM > 50 {
		realConsumedKWh = (consumedRange * (*a.ratedConsumptionWhKM)) / 1000.0
		whPerKM := roundTo((consumedRange*(*a.ratedConsumptionWhKM))/distanceKM, 1)
		td.AvgConsumptionWhKM = &whPerKM
	} else if distanceKM >= 0.1 && netKWh > 0 {
		whPerKM := roundTo((netKWh*1000.0)/distanceKM, 1)
		td.AvgConsumptionWhKM = &whPerKM
	}
	costKWh := netKWh
	if realConsumedKWh > 0 {
		costKWh = realConsumedKWh
	}
	if unitPrice != nil && *unitPrice > 0 && costKWh > 0 {
		cost := roundTo(costKWh*(*unitPrice), 2)
		td.EstimatedCost = &cost
	}
	if len(a.trip.samples) > 0 {
		td.SpeedSeries, td.PowerSeries = downsampleTripSamples(a.trip.samples, maxExportTrendPoints)
	}

	return td
}

func (a *Aggregator) detectFastChargerLocked() bool {
	if a.charge.isFastCharger != nil {
		return *a.charge.isFastCharger
	}
	if ft := strings.TrimSpace(a.charge.fastChargerType); ft != "" && !strings.EqualFold(ft, "<invalid>") && !strings.EqualFold(ft, "none") {
		return true
	}
	if a.charge.chargerPhases != nil && *a.charge.chargerPhases == 0 {
		return true
	}
	if a.charge.peakPowerKW >= 25 || (a.charge.chargerPowerKW != nil && *a.charge.chargerPowerKW >= 25) {
		return true
	}
	// Tesla 直流快充时车载交流充电机被旁路，典型特征为电压 <= 5V 且电流为 0A
	if a.charge.chargerPowerKW != nil && *a.charge.chargerPowerKW >= 3 &&
		(a.charge.chargerVoltageV == nil || *a.charge.chargerVoltageV <= 5) &&
		(a.charge.chargerCurrentA == nil || *a.charge.chargerCurrentA == 0) {
		return true
	}
	return false
}

func (a *Aggregator) effectiveChargeUnitPriceLocked(isFast bool, fallback *float64) *float64 {
	if a.charge.geofenceUnitPrice != nil && *a.charge.geofenceUnitPrice > 0 {
		return cloneFloatPtr(a.charge.geofenceUnitPrice)
	}
	if a.configUnitPrice > 0 {
		v := a.configUnitPrice
		return &v
	}
	if isFast && a.dbDCUnitPrice != nil && *a.dbDCUnitPrice > 0 {
		return cloneFloatPtr(a.dbDCUnitPrice)
	}
	if !isFast && a.dbACUnitPrice != nil && *a.dbACUnitPrice > 0 {
		return cloneFloatPtr(a.dbACUnitPrice)
	}
	return cloneFloatPtr(fallback)
}

// dcChargeRelativeFactor 给出典型 Tesla 直流快充在不同 SOC 下的相对功率衰减包络（0..1）
func dcChargeRelativeFactor(soc float64) float64 {
	type knot struct{ s, f float64 }
	knots := []knot{
		{0, 1.00},
		{45, 1.00},
		{60, 0.78},
		{75, 0.55},
		{85, 0.36},
		{90, 0.24},
		{95, 0.14},
		{100, 0.07},
	}
	if soc <= knots[0].s {
		return knots[0].f
	}
	for i := 1; i < len(knots); i++ {
		if soc <= knots[i].s {
			span := knots[i].s - knots[i-1].s
			k := (soc - knots[i-1].s) / span
			return knots[i-1].f + (knots[i].f-knots[i-1].f)*k
		}
	}
	return knots[len(knots)-1].f
}

// estimateRemainingChargeMinutesLocked 结合有效电池容量与分段降功率包络估算剩余充电分钟数
func (a *Aggregator) estimateRemainingChargeMinutesLocked(isFast bool, chPowerKW float64, curSOC, limitSOC *float64) *int {
	if !a.charge.active || chPowerKW < 1.0 || curSOC == nil || limitSOC == nil {
		return nil
	}
	cur := *curSOC
	lim := *limitSOC
	if cur < 0 {
		cur = 0
	}
	if lim > 100 {
		lim = 100
	}
	if lim <= cur+0.2 {
		zero := 0
		return &zero
	}

	// 1. 估算当前车辆有效电池包容量（kWh）：先验容量与本次已充反推容量平滑融合
	priorKWh := 62.0
	if cur >= 10 {
		if rng := a.currentRangeLocked(); rng != nil && *rng > 10 {
			ratedWhKM := 135.0
			if a.ratedConsumptionWhKM != nil && *a.ratedConsumptionWhKM > 80 {
				ratedWhKM = *a.ratedConsumptionWhKM
			}
			est := (*rng / (cur / 100.0)) * ratedWhKM / 1000.0
			if est >= 45 && est <= 115 {
				priorKWh = est
			}
		}
	}
	packKWh := priorKWh
	if a.charge.startBatteryPct != nil {
		deltaSOC := cur - *a.charge.startBatteryPct
		if deltaSOC >= 5 && a.charge.energyAddedKWh >= 1.5 {
			obs := a.charge.energyAddedKWh / (deltaSOC / 100.0)
			if obs < 45 {
				obs = 45
			} else if obs > 115 {
				obs = 115
			}
			w := math.Min(1.0, deltaSOC/20.0)
			packKWh = w*obs + (1.0-w)*priorKWh
		}
	}

	// 2. 以 1% SOC 为步长沿衰减功率曲线积分
	pCap := chPowerKW
	if a.charge.peakPowerKW > pCap {
		pCap = a.charge.peakPowerKW
	}
	curFactor := dcChargeRelativeFactor(cur)
	pScale := pCap
	if curFactor > 0.05 {
		pScale = chPowerKW / curFactor
	}

	var totalHours float64
	for s := cur; s < lim; {
		next := math.Min(lim, math.Floor(s)+1.0)
		if next <= s {
			next = math.Min(lim, s+1.0)
		}
		mid := (s + next) / 2.0
		stepKWh := packKWh * ((next - s) / 100.0)
		var pKW float64
		if !isFast {
			pKW = chPowerKW
			if mid > 95 {
				pKW = chPowerKW * (1.0 - 0.45*((mid-95.0)/5.0))
			}
			if pKW < 1.0 {
				pKW = 1.0
			}
		} else {
			pKW = math.Min(pCap, pScale*dcChargeRelativeFactor(mid))
			if pKW < 4.0 {
				pKW = 4.0
			}
		}
		totalHours += stepKWh / pKW
		s = next
	}

	mins := int(math.Round(totalHours * 60.0))
	if lim >= 99 && cur < 99 {
		mins += 2
	}
	if mins < 1 {
		mins = 1
	}
	return &mins
}

func (a *Aggregator) buildChargingSnapshotLocked(now time.Time, unitPrice *float64) *ChargingData {
	if a.charge.startedAt.IsZero() && !a.charge.active {
		return nil
	}
	endRef := now
	if !a.charge.active && !a.charge.endedAt.IsZero() {
		endRef = a.charge.endedAt
	}
	durationSec := int64(endRef.Sub(a.charge.startedAt).Seconds())
	if durationSec < 0 {
		durationSec = 0
	}

	endSOC := a.currentSOCLocked()
	if !a.charge.active && a.charge.endBatteryPct != nil {
		endSOC = a.charge.endBatteryPct
	}
	endRange := a.currentRangeLocked()
	if !a.charge.active && a.charge.endRangeKM != nil {
		endRange = a.charge.endRangeKM
	}

	// 计算包含待积分时间片的桩表估算耗电量（不修改底层状态）
	energyUsed := a.charge.energyUsedKWh
	if a.charge.active && a.charge.lastPowerKW != nil && !a.charge.lastPowerAt.IsZero() {
		dt := now.Sub(a.charge.lastPowerAt)
		if dt > 0 {
			if dt > maxPowerIntegrateGap {
				dt = maxPowerIntegrateGap
			}
			if *a.charge.lastPowerKW > 0 {
				energyUsed += (*a.charge.lastPowerKW) * (dt.Seconds() / 3600.0)
			}
		}
	}
	if a.charge.energyAddedKWh > energyUsed {
		energyUsed = a.charge.energyAddedKWh
	}

	isFast := a.detectFastChargerLocked()
	chargeUnitPrice := a.effectiveChargeUnitPriceLocked(isFast, unitPrice)

	var batteryPowerKW *float64
	var efficiencyPct *float64
	var estTimeMin *int
	if a.charge.active {
		if a.realtime.PowerKW != nil && *a.realtime.PowerKW < -0.5 {
			bp := roundTo(-(*a.realtime.PowerKW), 1)
			batteryPowerKW = &bp
			if a.charge.chargerPowerKW != nil && *a.charge.chargerPowerKW >= 1.0 {
				eff := (-(*a.realtime.PowerKW) / (*a.charge.chargerPowerKW)) * 100.0
				if eff > 100.0 {
					eff = 100.0
				}
				if eff > 0 {
					ev := roundTo(eff, 1)
					efficiencyPct = &ev
				}
			}
		}
		if a.charge.chargerPowerKW != nil && *a.charge.chargerPowerKW >= 1.0 {
			estTimeMin = a.estimateRemainingChargeMinutesLocked(isFast, *a.charge.chargerPowerKW, endSOC, a.charge.chargeLimitPct)
		}
	}

	cd := &ChargingData{
		Active:              a.charge.active,
		ChargeID:            a.charge.chargeID,
		StartedAtMs:         a.charge.startedAt.UnixMilli(),
		DurationSec:         durationSec,
		IsFastCharger:       &isFast,
		FastChargerType:     a.charge.fastChargerType,
		ChargerPowerKW:      cloneFloatPtr(a.charge.chargerPowerKW),
		BatteryPowerKW:      batteryPowerKW,
		ChargeEfficiencyPct: efficiencyPct,
		ChargerVoltageV:     cloneFloatPtr(a.charge.chargerVoltageV),
		ChargerCurrentA:     cloneFloatPtr(a.charge.chargerCurrentA),
		ChargerPhases:       cloneIntPtr(a.charge.chargerPhases),
		EnergyAddedKWh:      roundTo(a.charge.energyAddedKWh, 2),
		EnergyUsedKWh:       roundTo(energyUsed, 2),
		StartBatteryPct:     cloneFloatPtr(a.charge.startBatteryPct),
		EndBatteryPct:       cloneFloatPtr(endSOC),
		ChargeLimitPct:      cloneFloatPtr(a.charge.chargeLimitPct),
		StartRangeKM:        cloneFloatPtr(a.charge.startRangeKM),
		EndRangeKM:          cloneFloatPtr(endRange),
		TimeToFullMin:       cloneIntPtr(a.charge.timeToFullMin),
		EstTimeToFullMin:    estTimeMin,
		ChargeUnitPrice:     cloneFloatPtr(chargeUnitPrice),
	}
	if !a.charge.endedAt.IsZero() {
		cd.EndedAtMs = a.charge.endedAt.UnixMilli()
	}
	if a.charge.dbCost != nil && *a.charge.dbCost > 0 {
		c := roundTo(*a.charge.dbCost, 2)
		cd.EstimatedCost = &c
	} else if chargeUnitPrice != nil && *chargeUnitPrice > 0 && energyUsed > 0 {
		c := roundTo(energyUsed*(*chargeUnitPrice), 2)
		cd.EstimatedCost = &c
	}
	if len(a.charge.powerSamples) > 0 {
		cd.PowerSeries = downsampleFloatSeries(a.charge.powerSamples, maxExportTrendPoints)
	}
	return cd
}

func compactFloatSamples(samples *[]float64) {
	for len(*samples) > maxRawTrendSamples {
		src := *samples
		dst := make([]float64, 0, len(src)/2+1)
		for i := 0; i < len(src); i += 2 {
			if i+1 >= len(src) {
				dst = append(dst, src[i])
				break
			}
			dst = append(dst, (src[i]+src[i+1])/2.0)
		}
		*samples = dst
	}
}

func downsampleFloatSeries(samples []float64, maxPoints int) []float64 {
	n := len(samples)
	if n == 0 || maxPoints <= 0 {
		return nil
	}
	if n <= maxPoints {
		out := make([]float64, n)
		for i, v := range samples {
			out[i] = roundTo(v, 1)
		}
		return out
	}
	out := make([]float64, maxPoints)
	for i := 0; i < maxPoints; i++ {
		if i == maxPoints-1 {
			out[i] = roundTo(samples[n-1], 1)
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
		var sum float64
		for j := start; j < end; j++ {
			sum += samples[j]
		}
		out[i] = roundTo(sum/float64(end-start), 1)
	}
	return out
}

func cloneIntPtr(v *int) *int {
	if v == nil {
		return nil
	}
	c := *v
	return &c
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
