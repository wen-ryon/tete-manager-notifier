package db

import (
	"fmt"
	"log"
	"time"

	"github.com/wen-ryon/tete-manager-notifier/internal/config"
	"github.com/wen-ryon/tete-manager-notifier/internal/models"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var DB *gorm.DB

func Init(cfg *config.Config) error {
	dsn := fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%d sslmode=disable",
		cfg.DBHost, cfg.DBUser, cfg.DBPass, cfg.DBName, cfg.DBPort)

	newLogger := logger.New(
		log.New(log.Writer(), "\r\n", log.LstdFlags),
		logger.Config{
			SlowThreshold:             1 * time.Second,
			LogLevel:                  logger.Error,
			IgnoreRecordNotFoundError: true,
			Colorful:                  true,
		},
	)

	var err error
	DB, err = gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: newLogger,
	})

	if err != nil {
		return err
	}

	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}

	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(100)
	sqlDB.SetConnMaxLifetime(time.Hour)

	return nil
}

// GetCarName 获取车辆名称
func GetCarName(carID int) (string, error) {
	var car models.Car
	err := DB.Where("id = ?", carID).First(&car).Error
	if err != nil {
		return "我的 Tesla", err
	}
	return car.Name, nil
}

// GetCarEfficiencyWhKM 从 TeslaMate cars 表读取该车型的基准能耗（Wh/km）
func GetCarEfficiencyWhKM(carID int) (*float64, error) {
	if DB == nil {
		return nil, nil
	}
	type effRow struct {
		Efficiency *float64 `gorm:"column:efficiency"`
	}
	var row effRow
	err := DB.Table("cars").Select("efficiency").Where("id = ?", carID).Limit(1).Take(&row).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	if row.Efficiency == nil || *row.Efficiency <= 0 {
		return nil, nil
	}
	whPerKM := *row.Efficiency * 1000.0
	return &whPerKM, nil
}

type DriveWithSOC struct {
	models.Drive
	StartSOC float64 `gorm:"column:start_soc"`
	EndSOC   float64 `gorm:"column:end_soc"`
}

func GetLatestDrive(carID int) (*DriveWithSOC, error) {
	var result DriveWithSOC

	err := DB.Table("drives d").
		Select(`d.*, 
				COALESCE(start_pos.usable_battery_level, start_pos.battery_level, 0) as start_soc,
				COALESCE(end_pos.usable_battery_level, end_pos.battery_level, 0) as end_soc`).
		Joins("LEFT JOIN positions start_pos ON d.start_position_id = start_pos.id").
		Joins("LEFT JOIN positions end_pos ON d.end_position_id = end_pos.id").
		Where("d.car_id = ?", carID).
		Order("d.id desc").
		First(&result).Error

	return &result, err
}

// GetLatestCharge 联表查询 charges 表获取快充判断字段
func GetLatestCharge(carID int) (*models.Charge, error) {
	type Result struct {
		models.Charge
		FastChargerPresent *bool  `gorm:"column:fast_charger_present"`
		ChargerPhases      *int16 `gorm:"column:charger_phases"`
		ChargerPower       int16  `gorm:"column:charger_power"`
	}

	var result Result

	err := DB.Table("charging_processes cp").
		Select(`cp.*,
				c.fast_charger_present,
				c.charger_phases,
				c.charger_power`).
		Joins("LEFT JOIN charges c ON c.charging_process_id = cp.id").
		Where("cp.car_id = ?", carID).
		Order("cp.id desc").
		First(&result).Error

	if err != nil {
		return nil, err
	}

	// 把查询到的字段复制到 Charge struct
	charge := &result.Charge
	charge.FastChargerPresent = result.FastChargerPresent
	charge.ChargerPhases = result.ChargerPhases
	charge.ChargerPower = result.ChargerPower

	return charge, nil
}

// ActiveDriveAnchor 表示 TeslaMate 数据库中正在进行的行程起点信息
type ActiveDriveAnchor struct {
	DriveID         uint       `gorm:"column:id"`
	StartDate       time.Time  `gorm:"column:start_date"`
	StartOdometerKM *float64   `gorm:"column:start_km"`
	StartIdealKM    *float64   `gorm:"column:start_ideal_range_km"`
	StartRatedKM    *float64   `gorm:"column:start_rated_range_km"`
	StartSOC        *float64   `gorm:"column:start_soc"`
	MaxSpeedKMH     *float64   `gorm:"column:max_speed"`
}

// GetActiveDriveAnchor 查询当前尚未结束的行程（end_date IS NULL），用于在服务重启或中途上线时对齐行程起点
func GetActiveDriveAnchor(carID int) (*ActiveDriveAnchor, error) {
	if DB == nil {
		return nil, nil
	}

	var anchor ActiveDriveAnchor
	err := DB.Table("drives d").
		Select(`d.id,
				d.start_date,
				COALESCE(d.start_km, start_pos.odometer, first_pos.odometer) AS start_km,
				COALESCE(d.start_ideal_range_km, start_pos.ideal_battery_range_km, first_pos.ideal_battery_range_km) AS start_ideal_range_km,
				COALESCE(d.start_rated_range_km, start_pos.rated_battery_range_km, first_pos.rated_battery_range_km) AS start_rated_range_km,
				COALESCE(start_pos.usable_battery_level, start_pos.battery_level, first_pos.usable_battery_level, first_pos.battery_level) AS start_soc,
				(SELECT MAX(p.speed) FROM positions p WHERE p.drive_id = d.id) AS max_speed`).
		Joins("LEFT JOIN positions start_pos ON d.start_position_id = start_pos.id").
		Joins(`LEFT JOIN LATERAL (
				SELECT p.odometer, p.ideal_battery_range_km, p.rated_battery_range_km, p.usable_battery_level, p.battery_level
				FROM positions p
				WHERE p.drive_id = d.id
				ORDER BY p.date ASC
				LIMIT 1
			) first_pos ON true`).
		Where("d.car_id = ? AND d.end_date IS NULL", carID).
		Order("d.id DESC").
		Limit(1).
		Take(&anchor).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &anchor, nil
}

// DriveTrendSample 表示某次行程在数据库中的单条速度与功率采样点
type DriveTrendSample struct {
	Date     time.Time `gorm:"column:date"`
	SpeedKMH float64   `gorm:"column:speed"`
	PowerKW  float64   `gorm:"column:power"`
}

// GetDriveTrendSamples 查询指定行程的历史速度与功率点，用于中途上线、重启补全或回放上次行程曲线
func GetDriveTrendSamples(driveID uint) ([]DriveTrendSample, error) {
	if DB == nil || driveID == 0 {
		return nil, nil
	}

	var rows []DriveTrendSample
	err := DB.Table("positions").
		Select("date, COALESCE(speed, 0) AS speed, COALESCE(power, 0) AS power").
		Where("drive_id = ?", driveID).
		Order("date ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// CompletedDriveSummary 表示最近一次已结束行程的完整摘要，用于在未发车前展示上次行程
type CompletedDriveSummary struct {
	DriveID         uint       `gorm:"column:id"`
	StartDate       time.Time  `gorm:"column:start_date"`
	EndDate         time.Time  `gorm:"column:end_date"`
	DistanceKM      float64    `gorm:"column:distance"`
	StartOdometerKM *float64   `gorm:"column:start_km"`
	EndOdometerKM   *float64   `gorm:"column:end_km"`
	StartIdealKM    *float64   `gorm:"column:start_ideal_range_km"`
	EndIdealKM      *float64   `gorm:"column:end_ideal_range_km"`
	StartRatedKM    *float64   `gorm:"column:start_rated_range_km"`
	EndRatedKM      *float64   `gorm:"column:end_rated_range_km"`
	StartSOC        *float64   `gorm:"column:start_soc"`
	EndSOC          *float64   `gorm:"column:end_soc"`
	MaxSpeedKMH     *float64   `gorm:"column:max_speed"`
}

// GetLastCompletedDrive 查询最近一次已结束的有效行程
func GetLastCompletedDrive(carID int) (*CompletedDriveSummary, error) {
	if DB == nil {
		return nil, nil
	}

	var row CompletedDriveSummary
	err := DB.Table("drives d").
		Select(`d.id,
				d.start_date,
				d.end_date,
				COALESCE(d.distance, 0) AS distance,
				COALESCE(d.start_km, start_pos.odometer) AS start_km,
				COALESCE(d.end_km, end_pos.odometer) AS end_km,
				d.start_ideal_range_km,
				d.end_ideal_range_km,
				d.start_rated_range_km,
				d.end_rated_range_km,
				COALESCE(start_pos.usable_battery_level, start_pos.battery_level) AS start_soc,
				COALESCE(end_pos.usable_battery_level, end_pos.battery_level) AS end_soc,
				COALESCE(d.speed_max, (SELECT MAX(p.speed) FROM positions p WHERE p.drive_id = d.id)) AS max_speed`).
		Joins("LEFT JOIN positions start_pos ON d.start_position_id = start_pos.id").
		Joins("LEFT JOIN positions end_pos ON d.end_position_id = end_pos.id").
		Where("d.car_id = ? AND d.end_date IS NOT NULL", carID).
		Order("d.id DESC").
		Limit(1).
		Take(&row).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

// ChargeProcessSummary 表示最近一次（正在进行或已结束的）充电过程摘要
type ChargeProcessSummary struct {
	ChargeID          uint       `gorm:"column:id"`
	StartDate         time.Time  `gorm:"column:start_date"`
	EndDate           *time.Time `gorm:"column:end_date"`
	EnergyAddedKWh    float64    `gorm:"column:charge_energy_added"`
	EnergyUsedKWh     float64    `gorm:"column:charge_energy_used"`
	StartBatteryPct   *float64   `gorm:"column:start_battery_level"`
	EndBatteryPct     *float64   `gorm:"column:end_battery_level"`
	StartIdealKM      *float64   `gorm:"column:start_ideal_range_km"`
	EndIdealKM        *float64   `gorm:"column:end_ideal_range_km"`
	StartRatedKM      *float64   `gorm:"column:start_rated_range_km"`
	EndRatedKM        *float64   `gorm:"column:end_rated_range_km"`
	Cost              *float64   `gorm:"column:cost"`
	GeofenceUnitPrice *float64   `gorm:"column:geofence_unit_price"`
	IsFastCharger     *bool      `gorm:"column:is_fast_charger"`
}

// GetLatestChargeSummary 查询最近一次充电记录（优先返回进行中的，否则返回最近已结束的）
func GetLatestChargeSummary(carID int) (*ChargeProcessSummary, error) {
	if DB == nil {
		return nil, nil
	}

	var row ChargeProcessSummary
	err := DB.Table("charging_processes cp").
		Select(`cp.id,
				cp.start_date,
				cp.end_date,
				COALESCE(cp.charge_energy_added, 0) AS charge_energy_added,
				COALESCE(cp.charge_energy_used, 0) AS charge_energy_used,
				cp.start_battery_level,
				cp.end_battery_level,
				cp.start_ideal_range_km,
				cp.end_ideal_range_km,
				cp.start_rated_range_km,
				cp.end_rated_range_km,
				cp.cost,
				CASE WHEN g.billing_type = 'per_kwh' AND g.cost_per_unit > 0 THEN g.cost_per_unit ELSE NULL END AS geofence_unit_price,
				(SELECT BOOL_OR(COALESCE(c.fast_charger_present, false) OR COALESCE(c.charger_power, 0) >= 25) FROM charges c WHERE c.charging_process_id = cp.id) AS is_fast_charger`).
		Joins("LEFT JOIN geofences g ON cp.geofence_id = g.id").
		Where("cp.car_id = ?", carID).
		Order("cp.id DESC").
		Limit(1).
		Take(&row).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

// GetChargePowerSeries 查询指定充电过程的历史功率曲线（kW）
func GetChargePowerSeries(chargeID uint) ([]float64, error) {
	if DB == nil || chargeID == 0 {
		return nil, nil
	}
	var powers []float64
	err := DB.Table("charges").
		Select("COALESCE(charger_power, 0)").
		Where("charging_process_id = ?", chargeID).
		Order("date ASC").
		Pluck("COALESCE(charger_power, 0)", &powers).Error
	if err != nil {
		return nil, err
	}
	return powers, nil
}

// GetLastChargeUnitPrice 从最近一次已结束且记录了费用的充电中计算单价（元/kWh）
func GetLastChargeUnitPrice(carID int) (*float64, error) {
	if DB == nil {
		return nil, nil
	}

	type priceRow struct {
		Cost              *float64 `gorm:"column:cost"`
		ChargeEnergyAdded float64  `gorm:"column:charge_energy_added"`
		ChargeEnergyUsed  float64  `gorm:"column:charge_energy_used"`
	}
	var row priceRow
	err := DB.Table("charging_processes").
		Select("cost, COALESCE(charge_energy_added, 0) AS charge_energy_added, COALESCE(charge_energy_used, 0) AS charge_energy_used").
		Where("car_id = ? AND end_date IS NOT NULL AND cost IS NOT NULL AND cost > 0 AND (charge_energy_added > 0 OR charge_energy_used > 0)", carID).
		Order("id DESC").
		Limit(1).
		Take(&row).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	denom := row.ChargeEnergyUsed
	if row.ChargeEnergyAdded > denom {
		denom = row.ChargeEnergyAdded
	}
	if row.Cost == nil || denom <= 0 {
		return nil, nil
	}
	unitPrice := *row.Cost / denom
	return &unitPrice, nil
}

// GetLastChargeUnitPriceByFast 按直流快充/交流慢充分类查询最近一次已计费充电的平均单价（元/kWh）
func GetLastChargeUnitPriceByFast(carID int, fast bool) (*float64, error) {
	if DB == nil {
		return nil, nil
	}
	type priceRow struct {
		Cost              *float64 `gorm:"column:cost"`
		ChargeEnergyAdded float64  `gorm:"column:charge_energy_added"`
		ChargeEnergyUsed  float64  `gorm:"column:charge_energy_used"`
	}
	fastCond := "EXISTS (SELECT 1 FROM charges c WHERE c.charging_process_id = cp.id AND (COALESCE(c.fast_charger_present, false) = true OR COALESCE(c.charger_power, 0) >= 25))"
	if !fast {
		fastCond = "NOT " + fastCond
	}
	var row priceRow
	err := DB.Table("charging_processes cp").
		Select("cp.cost, COALESCE(cp.charge_energy_added, 0) AS charge_energy_added, COALESCE(cp.charge_energy_used, 0) AS charge_energy_used").
		Where("cp.car_id = ? AND cp.end_date IS NOT NULL AND cp.cost IS NOT NULL AND cp.cost > 0 AND (cp.charge_energy_added > 0 OR cp.charge_energy_used > 0) AND "+fastCond, carID).
		Order("cp.id DESC").
		Limit(1).
		Take(&row).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	denom := row.ChargeEnergyUsed
	if row.ChargeEnergyAdded > denom {
		denom = row.ChargeEnergyAdded
	}
	if row.Cost == nil || denom <= 0 {
		return nil, nil
	}
	unitPrice := *row.Cost / denom
	return &unitPrice, nil
}
