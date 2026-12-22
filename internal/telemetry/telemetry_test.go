package telemetry

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/wen-ryon/tete-manager-notifier/internal/db"
)

type stubAnchorProvider struct {
	anchor        *db.ActiveDriveAnchor
	unitPrice     *float64
	acUnitPrice   *float64
	dcUnitPrice   *float64
	efficiency    *float64
	trends        []db.DriveTrendSample
	lastDrive     *db.CompletedDriveSummary
	latestCharge  *db.ChargeProcessSummary
	chargePowers  []float64
}

func (s stubAnchorProvider) GetActiveDriveAnchor(carID int) (*db.ActiveDriveAnchor, error) {
	return s.anchor, nil
}

func (s stubAnchorProvider) GetLastChargeUnitPrice(carID int) (*float64, error) {
	return s.unitPrice, nil
}

func (s stubAnchorProvider) GetLastChargeUnitPriceByFast(carID int, fast bool) (*float64, error) {
	if fast {
		return s.dcUnitPrice, nil
	}
	return s.acUnitPrice, nil
}

func (s stubAnchorProvider) GetCarEfficiencyWhKM(carID int) (*float64, error) {
	return s.efficiency, nil
}

func (s stubAnchorProvider) GetDriveTrendSamples(driveID uint) ([]db.DriveTrendSample, error) {
	return s.trends, nil
}

func (s stubAnchorProvider) GetLastCompletedDrive(carID int) (*db.CompletedDriveSummary, error) {
	return s.lastDrive, nil
}

func (s stubAnchorProvider) GetLatestChargeSummary(carID int) (*db.ChargeProcessSummary, error) {
	return s.latestCharge, nil
}

func (s stubAnchorProvider) GetChargePowerSeries(chargeID uint) ([]float64, error) {
	return s.chargePowers, nil
}

func floatPtr(v float64) *float64 { return &v }

func TestAggregatorTripLifecycleAndEnergyIntegration(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	agg := NewAggregator(1, 0.8, nil)
	agg.nowFn = func() time.Time { return now }
	agg.SetCarName("Model Y")

	// 初始停车状态
	agg.HandleMQTTMessage("teslamate/cars/1/state", "online")
	agg.HandleMQTTMessage("teslamate/cars/1/shift_state", "P")
	agg.HandleMQTTMessage("teslamate/cars/1/odometer", "10000.0")
	agg.HandleMQTTMessage("teslamate/cars/1/battery_level", "80")
	agg.HandleMQTTMessage("teslamate/cars/1/ideal_battery_range_km", "400.0")
	agg.HandleMQTTMessage("teslamate/cars/1/inside_temp", "21.5")
	agg.HandleMQTTMessage("teslamate/cars/1/outside_temp", "12.0")
	agg.HandleMQTTMessage("teslamate/cars/1/tpms_pressure_fl", "2.85")
	agg.HandleMQTTMessage("teslamate/cars/1/tpms_pressure_fr", "2.86")
	agg.HandleMQTTMessage("teslamate/cars/1/tpms_pressure_rl", "2.90")
	agg.HandleMQTTMessage("teslamate/cars/1/tpms_pressure_rr", "2.88")

	// 开始行驶
	now = now.Add(5 * time.Second)
	agg.HandleMQTTMessage("teslamate/cars/1/shift_state", "D")
	agg.HandleMQTTMessage("teslamate/cars/1/state", "driving")
	agg.HandleMQTTMessage("teslamate/cars/1/power", "36") // 36 kW
	agg.HandleMQTTMessage("teslamate/cars/1/speed", "72")

	// 10 秒后：36kW * 10/3600 = 0.100 kWh
	now = now.Add(10 * time.Second)
	agg.HandleMQTTMessage("teslamate/cars/1/power", "-18") // 开始回收 -18 kW
	agg.HandleMQTTMessage("teslamate/cars/1/speed", "90")
	agg.HandleMQTTMessage("teslamate/cars/1/odometer", "10002.0")

	midSnap := agg.Snapshot()
	if midSnap.Realtime.InstantConsumptionWhKM == nil || *midSnap.Realtime.InstantConsumptionWhKM != -200.0 {
		t.Fatalf("expected instant_consumption_wh_km -200.0, got %v", midSnap.Realtime.InstantConsumptionWhKM)
	}

	// 再过 10 秒：回收 18kW * 10/3600 = 0.050 kWh，净耗电 0.050 kWh
	now = now.Add(10 * time.Second)
	agg.HandleMQTTMessage("teslamate/cars/1/power", "0")
	agg.HandleMQTTMessage("teslamate/cars/1/odometer", "10005.0")
	agg.HandleMQTTMessage("teslamate/cars/1/battery_level", "79")
	agg.HandleMQTTMessage("teslamate/cars/1/ideal_battery_range_km", "394.0")

	snap := agg.Snapshot()
	if snap.CarName != "Model Y" {
		t.Fatalf("unexpected car name: %q", snap.CarName)
	}
	if !snap.Trip.Active {
		t.Fatalf("expected active trip")
	}
	if snap.Trip.DurationSec != 20 {
		t.Fatalf("expected duration 20s, got %d", snap.Trip.DurationSec)
	}
	if snap.Trip.DistanceKM != 5.0 {
		t.Fatalf("expected distance 5.0km, got %v", snap.Trip.DistanceKM)
	}
	if snap.Trip.MaxSpeedKMH != 90.0 {
		t.Fatalf("expected max speed 90.0, got %v", snap.Trip.MaxSpeedKMH)
	}
	if snap.Trip.UsedKWh != 0.1 {
		t.Fatalf("expected used_kwh 0.1, got %v", snap.Trip.UsedKWh)
	}
	if snap.Trip.RecoveredKWh != 0.05 {
		t.Fatalf("expected recovered_kwh 0.05, got %v", snap.Trip.RecoveredKWh)
	}
	if len(snap.Trip.SpeedSeries) < 3 || len(snap.Trip.PowerSeries) < 3 {
		t.Fatalf("expected trip trend series to record samples, got speed=%v power=%v", snap.Trip.SpeedSeries, snap.Trip.PowerSeries)
	}
	if snap.Trip.SpeedSeries[len(snap.Trip.SpeedSeries)-1] != 90 || snap.Trip.PowerSeries[len(snap.Trip.PowerSeries)-1] != 0 {
		t.Fatalf("unexpected latest trend point: speed=%v power=%v", snap.Trip.SpeedSeries, snap.Trip.PowerSeries)
	}
	if snap.Trip.NetKWh != 0.05 {
		t.Fatalf("expected net_kwh 0.05, got %v", snap.Trip.NetKWh)
	}
	if snap.Trip.RecoveryRatePct == nil || *snap.Trip.RecoveryRatePct != 50.0 {
		t.Fatalf("expected recovery_rate_pct 50.0, got %v", snap.Trip.RecoveryRatePct)
	}
	if snap.Trip.BatteryDeltaPct == nil || *snap.Trip.BatteryDeltaPct != -1.0 {
		t.Fatalf("expected battery_delta_pct -1.0, got %v", snap.Trip.BatteryDeltaPct)
	}
	if snap.Trip.RangeDeltaKM == nil || *snap.Trip.RangeDeltaKM != -6.0 {
		t.Fatalf("expected range_delta_km -6.0, got %v", snap.Trip.RangeDeltaKM)
	}
	if snap.Trip.EstimatedCost == nil || *snap.Trip.EstimatedCost != 0.04 {
		t.Fatalf("expected estimated_cost 0.04, got %v", snap.Trip.EstimatedCost)
	}
	if snap.TPMS.FL == nil || *snap.TPMS.FL != 2.85 {
		t.Fatalf("expected TPMS FL 2.85, got %v", snap.TPMS.FL)
	}

	// 挂 P 停车后应冻结行程时长而不是立即清空
	now = now.Add(5 * time.Second)
	agg.HandleMQTTMessage("teslamate/cars/1/shift_state", "P")
	agg.HandleMQTTMessage("teslamate/cars/1/state", "online")

	now = now.Add(30 * time.Second)
	parkedSnap := agg.Snapshot()
	if parkedSnap.Trip.Active {
		t.Fatalf("expected trip to be inactive after parking")
	}
	if parkedSnap.Trip.DurationSec != 25 {
		t.Fatalf("expected frozen duration 25s, got %d", parkedSnap.Trip.DurationSec)
	}
	if parkedSnap.Trip.DistanceKM != 5.0 {
		t.Fatalf("expected preserved distance 5.0km, got %v", parkedSnap.Trip.DistanceKM)
	}

	// TeslaMate 已结束行程（state=online & shift=P）后，再次挂 D 应立即开启新行程
	now = now.Add(5 * time.Second)
	agg.HandleMQTTMessage("teslamate/cars/1/shift_state", "D")
	agg.HandleMQTTMessage("teslamate/cars/1/state", "driving")
	newSnap := agg.Snapshot()
	if !newSnap.Trip.Active || newSnap.Trip.DistanceKM != 0 || newSnap.Trip.DurationSec != 0 {
		t.Fatalf("expected fresh trip after drive end, got active=%v dist=%v dur=%d", newSnap.Trip.Active, newSnap.Trip.DistanceKM, newSnap.Trip.DurationSec)
	}
}

func TestAggregatorBootstrapFromDBAnchor(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 15, 0, 0, time.UTC)
	provider := stubAnchorProvider{
		anchor: &db.ActiveDriveAnchor{
			DriveID:         42,
			StartDate:       now.Add(-10 * time.Minute),
			StartOdometerKM: floatPtr(25000.0),
			StartIdealKM:    floatPtr(350.0),
			StartSOC:        floatPtr(75.0),
			MaxSpeedKMH:     floatPtr(110.0),
		},
		unitPrice:  floatPtr(1.25),
		efficiency: floatPtr(146.5),
	}
	agg := NewAggregator(1, 0, provider)
	agg.nowFn = func() time.Time { return now }
	agg.BootstrapFromDB()

	agg.HandleMQTTMessage("teslamate/cars/1/odometer", "25012.5")
	agg.HandleMQTTMessage("teslamate/cars/1/battery_level", "72")
	agg.HandleMQTTMessage("teslamate/cars/1/ideal_battery_range_km", "335.0")

	snap := agg.Snapshot()
	if !snap.Trip.Active || snap.Trip.DriveID != 42 {
		t.Fatalf("expected anchored active drive 42, got active=%v id=%d", snap.Trip.Active, snap.Trip.DriveID)
	}
	if snap.Trip.DurationSec != 600 {
		t.Fatalf("expected duration 600s, got %d", snap.Trip.DurationSec)
	}
	if snap.Trip.DistanceKM != 12.5 {
		t.Fatalf("expected distance 12.5km, got %v", snap.Trip.DistanceKM)
	}
	if snap.Trip.MaxSpeedKMH != 110.0 {
		t.Fatalf("expected max speed 110, got %v", snap.Trip.MaxSpeedKMH)
	}
	if snap.UnitPrice == nil || *snap.UnitPrice != 1.25 {
		t.Fatalf("expected unit price 1.25, got %v", snap.UnitPrice)
	}
	if snap.RatedConsumptionWhKM == nil || *snap.RatedConsumptionWhKM != 146.5 {
		t.Fatalf("expected rated_consumption_wh_km 146.5, got %v", snap.RatedConsumptionWhKM)
	}
}

func TestTelemetryServerAuthSnapshotAndWS(t *testing.T) {
	agg := NewAggregator(1, 0.5, nil)
	agg.SetCarName("TestCar")
	srv, err := NewServer(agg, "secret-token-123", 100*time.Millisecond)
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. healthz 无需鉴权
	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatalf("healthz request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on healthz, got %d", resp.StatusCode)
	}

	// 2. snapshot 缺少或错误 token 返回 401
	resp, err = http.Get(ts.URL + "/api/v1/telemetry/snapshot")
	if err != nil {
		t.Fatalf("snapshot unauth request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// 3. snapshot 携带正确 Bearer Token 返回 200
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/telemetry/snapshot", nil)
	req.Header.Set("Authorization", "Bearer secret-token-123")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("snapshot auth request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with valid token, got %d", resp.StatusCode)
	}
	var snap Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		t.Fatalf("decode snapshot failed: %v", err)
	}
	if snap.CarName != "TestCar" || snap.ProtocolVersion != ProtocolVersion {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	// 4. WebSocket 鉴权拒绝
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/telemetry/ws"
	_, wsResp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err == nil {
		t.Fatalf("expected unauthorized websocket dial to fail")
	}
	if wsResp != nil && wsResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthorized ws, got %d", wsResp.StatusCode)
	}

	// 5. WebSocket 鉴权通过并收到初始快照与实时更新
	headers := http.Header{"Authorization": []string{"Bearer secret-token-123"}}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatalf("authorized websocket dial failed: %v", err)
	}
	defer conn.Close()

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read initial ws snapshot failed: %v", err)
	}
	var initial Snapshot
	if err := json.Unmarshal(raw, &initial); err != nil {
		t.Fatalf("unmarshal initial snapshot failed: %v", err)
	}
	if initial.CarName != "TestCar" {
		t.Fatalf("unexpected initial ws car name: %q", initial.CarName)
	}

	// 触发实时速度更新
	agg.HandleMQTTMessage("teslamate/cars/1/speed", "88")
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, rawUpdate, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read updated ws snapshot failed: %v", err)
	}
	var updated Snapshot
	if err := json.Unmarshal(rawUpdate, &updated); err != nil {
		t.Fatalf("unmarshal updated snapshot failed: %v", err)
	}
	if updated.Realtime.SpeedKMH == nil || *updated.Realtime.SpeedKMH != 88 {
		t.Fatalf("expected updated speed 88, got %v", updated.Realtime.SpeedKMH)
	}
}

func TestAggregatorStandbyLastTripAndCharging(t *testing.T) {
	base := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	chargeEnd := base.Add(3 * time.Hour)
	provider := stubAnchorProvider{
		unitPrice:  floatPtr(0.75),
		efficiency: floatPtr(134.5),
		lastDrive: &db.CompletedDriveSummary{
			DriveID:      77,
			StartDate:    base,
			EndDate:      base.Add(30 * time.Minute),
			DistanceKM:   24.6,
			StartIdealKM: floatPtr(392),
			EndIdealKM:   floatPtr(365),
			StartSOC:     floatPtr(76),
			EndSOC:       floatPtr(71),
			MaxSpeedKMH:  floatPtr(108),
		},
		trends: []db.DriveTrendSample{
			{Date: base, SpeedKMH: 50, PowerKW: 20},
			{Date: base.Add(15 * time.Minute), SpeedKMH: 80, PowerKW: 16},
			{Date: base.Add(30 * time.Minute), SpeedKMH: 40, PowerKW: -12},
		},
		latestCharge: &db.ChargeProcessSummary{
			ChargeID:        88,
			StartDate:       base.Add(1 * time.Hour),
			EndDate:         &chargeEnd,
			EnergyAddedKWh:  22.5,
			StartBatteryPct: floatPtr(50),
			EndBatteryPct:   floatPtr(90),
			StartIdealKM:    floatPtr(250),
			EndIdealKM:      floatPtr(450),
			Cost:            floatPtr(16.88),
		},
		chargePowers: []float64{11, 11, 11, 7},
	}

	now := base.Add(4 * time.Hour)
	agg := NewAggregator(1, 0, provider)
	agg.nowFn = func() time.Time { return now }
	agg.BootstrapFromDB()

	snap := agg.Snapshot()
	if snap.Trip.Active {
		t.Fatalf("expected standby last trip to be inactive")
	}
	if snap.Trip.DistanceKM != 24.6 || snap.Trip.DurationSec != 1800 {
		t.Fatalf("unexpected last trip summary: dist=%v dur=%d", snap.Trip.DistanceKM, snap.Trip.DurationSec)
	}
	if snap.Trip.EndBatteryLevel == nil || *snap.Trip.EndBatteryLevel != 71 {
		t.Fatalf("expected last trip end_battery_level 71, got %v", snap.Trip.EndBatteryLevel)
	}
	if snap.Charging == nil || snap.Charging.Active || snap.Charging.EnergyAddedKWh != 22.5 || len(snap.Charging.PowerSeries) != 4 {
		t.Fatalf("unexpected last charge summary: %+v", snap.Charging)
	}

	// 模拟进入实时充电状态
	now = now.Add(5 * time.Minute)
	agg.HandleMQTTMessage("teslamate/cars/1/state", "charging")
	agg.HandleMQTTMessage("teslamate/cars/1/charging_state", "Charging")
	agg.HandleMQTTMessage("teslamate/cars/1/charger_power", "11")
	agg.HandleMQTTMessage("teslamate/cars/1/charger_voltage", "228")
	agg.HandleMQTTMessage("teslamate/cars/1/charger_actual_current", "16")
	agg.HandleMQTTMessage("teslamate/cars/1/charger_phases", "3")
	agg.HandleMQTTMessage("teslamate/cars/1/charge_energy_added", "4.2")
	agg.HandleMQTTMessage("teslamate/cars/1/charge_limit_soc", "90")
	agg.HandleMQTTMessage("teslamate/cars/1/time_to_full_charge", "1.5")

	chSnap := agg.Snapshot()
	if chSnap.Charging == nil || !chSnap.Charging.Active {
		t.Fatalf("expected active charging snapshot, got %+v", chSnap.Charging)
	}
	if chSnap.Charging.ChargerPowerKW == nil || *chSnap.Charging.ChargerPowerKW != 11 {
		t.Fatalf("expected charger_power_kw 11, got %v", chSnap.Charging.ChargerPowerKW)
	}
	if chSnap.Charging.TimeToFullMin == nil || *chSnap.Charging.TimeToFullMin != 90 {
		t.Fatalf("expected time_to_full_min 90, got %v", chSnap.Charging.TimeToFullMin)
	}
}

func TestAggregatorShiftPStartsNewTripAndRecalibratesAnchor(t *testing.T) {
	base := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	now := base
	provider := &stubAnchorProvider{
		anchor: &db.ActiveDriveAnchor{
			DriveID:         2009,
			StartDate:       base,
			StartOdometerKM: floatPtr(71530.67),
			StartIdealKM:    floatPtr(407.79),
			StartSOC:        floatPtr(92),
		},
	}

	agg := NewAggregator(1, 0.71, provider)
	agg.nowFn = func() time.Time { return now }

	// 模拟行程启动前内存里残留了旧 MQTT 保留值（430.55 km / 97%）
	agg.HandleMQTTMessage("teslamate/cars/1/ideal_battery_range_km", "430.55")
	agg.HandleMQTTMessage("teslamate/cars/1/usable_battery_level", "97")
	agg.HandleMQTTMessage("teslamate/cars/1/odometer", "71530.67")
	agg.HandleMQTTMessage("teslamate/cars/1/shift_state", "D")
	agg.HandleMQTTMessage("teslamate/cars/1/state", "driving")

	// 数据库首条 position 落库后校准起点，应覆盖残留的 430.55 / 97
	agg.SyncActiveDriveFromDB()

	now = now.Add(10 * time.Minute)
	agg.HandleMQTTMessage("teslamate/cars/1/odometer", "71550.67") // +20 km
	agg.HandleMQTTMessage("teslamate/cars/1/ideal_battery_range_km", "385.79") // -22 km
	agg.HandleMQTTMessage("teslamate/cars/1/usable_battery_level", "87")

	snap1 := agg.Snapshot()
	if snap1.Trip.StartRangeKM == nil || *snap1.Trip.StartRangeKM != 407.79 {
		t.Fatalf("expected DB-calibrated start_range_km 407.79, got %v", snap1.Trip.StartRangeKM)
	}
	if snap1.Trip.RangeEfficiencyPct == nil || *snap1.Trip.RangeEfficiencyPct < 90 || *snap1.Trip.RangeEfficiencyPct > 91.5 {
		t.Fatalf("expected range efficiency ~90.9%%, got %v", snap1.Trip.RangeEfficiencyPct)
	}

	// 模拟挂 P 档且 TeslaMate 结束行程（state=online, shift=P）
	now = now.Add(5 * time.Second)
	agg.HandleMQTTMessage("teslamate/cars/1/shift_state", "P")
	agg.HandleMQTTMessage("teslamate/cars/1/state", "online")
	if agg.Snapshot().Trip.Active {
		t.Fatalf("expected trip to finish on state=online & shift=P")
	}

	// 8 秒后再次挂 D 档发车（此前 120s grace window 会误续接旧行程，现在应开启全新行程）
	now = now.Add(8 * time.Second)
	provider.anchor = &db.ActiveDriveAnchor{
		DriveID:         2010,
		StartDate:       now,
		StartOdometerKM: floatPtr(71550.67),
		StartIdealKM:    floatPtr(385.79),
		StartSOC:        floatPtr(87),
	}
	agg.HandleMQTTMessage("teslamate/cars/1/shift_state", "D")
	agg.HandleMQTTMessage("teslamate/cars/1/state", "driving")
	agg.SyncActiveDriveFromDB()

	now = now.Add(2 * time.Minute)
	agg.HandleMQTTMessage("teslamate/cars/1/odometer", "71552.67") // +2 km
	agg.HandleMQTTMessage("teslamate/cars/1/ideal_battery_range_km", "383.79")

	snap2 := agg.Snapshot()
	if !snap2.Trip.Active || snap2.Trip.DriveID != 2010 {
		t.Fatalf("expected new active drive 2010, got active=%v id=%d", snap2.Trip.Active, snap2.Trip.DriveID)
	}
	if snap2.Trip.DistanceKM != 2 {
		t.Fatalf("expected new trip distance 2 km (not accumulated 22 km), got %v", snap2.Trip.DistanceKM)
	}
	if snap2.Trip.DurationSec != 120 {
		t.Fatalf("expected new trip duration 120s, got %d", snap2.Trip.DurationSec)
	}
}

func TestAggregatorDCFastChargingMetricsAndTaperEstimation(t *testing.T) {
	now := time.Date(2026, 12, 23, 0, 20, 0, 0, time.UTC)
	provider := &stubAnchorProvider{
		unitPrice:   floatPtr(0.71),
		acUnitPrice: floatPtr(0.55),
		dcUnitPrice: floatPtr(1.38),
		efficiency:  floatPtr(134.5),
	}
	agg := NewAggregator(1, 0, provider)
	agg.nowFn = func() time.Time { return now }
	agg.BootstrapFromDB()

	// 插枪起步瞬间：功率仅 3 kW、电压 2V、电流 0A，应立即识别为直流快充而非交流慢充
	agg.HandleMQTTMessage("teslamate/cars/1/battery_level", "12")
	agg.HandleMQTTMessage("teslamate/cars/1/ideal_battery_range_km", "51.6")
	agg.HandleMQTTMessage("teslamate/cars/1/charge_limit_soc", "90")
	agg.HandleMQTTMessage("teslamate/cars/1/charger_voltage", "2")
	agg.HandleMQTTMessage("teslamate/cars/1/charger_actual_current", "0")
	agg.HandleMQTTMessage("teslamate/cars/1/state", "charging")
	agg.HandleMQTTMessage("teslamate/cars/1/charging_state", "Charging")
	agg.HandleMQTTMessage("teslamate/cars/1/charger_power", "3")

	startSnap := agg.Snapshot()
	if startSnap.Charging == nil || startSnap.Charging.IsFastCharger == nil || !*startSnap.Charging.IsFastCharger {
		t.Fatalf("expected DC fast charger detected at 3kW ramp-up, got %+v", startSnap.Charging)
	}
	if !agg.IsChargeActive() {
		t.Fatalf("expected IsChargeActive() true")
	}

	// 充至 29%、桩功率 91 kW、入池功率 -83 kW、已充入 10.64 kWh
	now = now.Add(20 * time.Second)
	agg.HandleMQTTMessage("teslamate/cars/1/charger_power", "91")
	now = now.Add(20 * time.Second)
	agg.HandleMQTTMessage("teslamate/cars/1/power", "-83")
	agg.HandleMQTTMessage("teslamate/cars/1/battery_level", "29")
	agg.HandleMQTTMessage("teslamate/cars/1/ideal_battery_range_km", "130.23")
	agg.HandleMQTTMessage("teslamate/cars/1/charge_energy_added", "10.64")
	agg.HandleMQTTMessage("teslamate/cars/1/time_to_full_charge", "0.5")

	snap := agg.Snapshot()
	ch := snap.Charging
	if ch == nil {
		t.Fatalf("expected charging snapshot")
	}
	if ch.BatteryPowerKW == nil || *ch.BatteryPowerKW != 83 {
		t.Fatalf("expected battery_power_kw=83, got %v", ch.BatteryPowerKW)
	}
	if ch.ChargeEfficiencyPct == nil || *ch.ChargeEfficiencyPct < 90 || *ch.ChargeEfficiencyPct > 92 {
		t.Fatalf("expected charge_efficiency_pct around 91.2, got %v", ch.ChargeEfficiencyPct)
	}
	// 直流快充应优先使用最近直流单价 1.38（而非上次家充/总单价 0.71）
	if ch.ChargeUnitPrice == nil || *ch.ChargeUnitPrice != 1.38 {
		t.Fatalf("expected DC unit price 1.38, got %v", ch.ChargeUnitPrice)
	}
	// 分段降功率估算（29% -> 90%，91 kW，~62 kWh）应明显大于车机乐观 30 分钟（约 38~50 分钟）
	if ch.EstTimeToFullMin == nil || *ch.EstTimeToFullMin < 36 || *ch.EstTimeToFullMin > 55 {
		t.Fatalf("expected tapered est_time_to_full_min in [36,55], got %v", ch.EstTimeToFullMin)
	}
}

func TestAggregatorAvgConsumptionMatchesRealRangeDrop(t *testing.T) {
	now := time.Date(2026, 12, 23, 1, 15, 0, 0, time.UTC)
	rated := 134.5
	price := 0.55
	provider := &stubAnchorProvider{
		efficiency: &rated,
		unitPrice:  &price,
	}
	agg := NewAggregator(1, 0, provider)
	agg.nowFn = func() time.Time { return now }
	agg.BootstrapFromDB()

	agg.HandleMQTTMessage("teslamate/cars/1/odometer", "10000.0")
	agg.HandleMQTTMessage("teslamate/cars/1/ideal_battery_range_km", "400.0")
	agg.HandleMQTTMessage("teslamate/cars/1/power", "10")
	agg.HandleMQTTMessage("teslamate/cars/1/shift_state", "D")
	agg.HandleMQTTMessage("teslamate/cars/1/state", "driving")

	// 行驶 10 km，驱动功率积分仅约 1.2 kWh（120 Wh/km），但因空调/热管理表显掉电 11.0 km
	now = now.Add(7*time.Minute + 12*time.Second) // 0.12 h -> 1.2 kWh
	agg.HandleMQTTMessage("teslamate/cars/1/odometer", "10010.0")
	agg.HandleMQTTMessage("teslamate/cars/1/ideal_battery_range_km", "389.0")
	agg.HandleMQTTMessage("teslamate/cars/1/power", "10")

	snap := agg.Snapshot()
	if snap.Trip.RangeEfficiencyPct == nil || *snap.Trip.RangeEfficiencyPct != 90.9 {
		t.Fatalf("expected range_efficiency_pct=90.9, got %v", snap.Trip.RangeEfficiencyPct)
	}
	// 11.0 * 134.5 / 10.0 = 147.95 -> 148.0 Wh/km（与 90.9% 达成率严格自洽）
	if snap.Trip.AvgConsumptionWhKM == nil || *snap.Trip.AvgConsumptionWhKM != 148.0 {
		t.Fatalf("expected avg_consumption_wh_km=148.0, got %v", snap.Trip.AvgConsumptionWhKM)
	}
	// 费用按真实掉电 11.0 * 0.1345 = 1.4795 kWh * 0.55 = 0.81 元
	if snap.Trip.EstimatedCost == nil || *snap.Trip.EstimatedCost != 0.81 {
		t.Fatalf("expected estimated_cost=0.81, got %v", snap.Trip.EstimatedCost)
	}
}
