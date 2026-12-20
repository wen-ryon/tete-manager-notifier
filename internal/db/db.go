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
				COALESCE(d.start_km, start_pos.odometer) AS start_km,
				d.start_ideal_range_km,
				d.start_rated_range_km,
				COALESCE(start_pos.usable_battery_level, start_pos.battery_level) AS start_soc,
				(SELECT MAX(p.speed) FROM positions p WHERE p.drive_id = d.id) AS max_speed`).
		Joins("LEFT JOIN positions start_pos ON d.start_position_id = start_pos.id").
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
	SpeedKMH float64 `gorm:"column:speed"`
	PowerKW  float64 `gorm:"column:power"`
}

// GetDriveTrendSamples 查询指定行程的历史速度与功率点，用于中途上线或重启后补全本程趋势曲线
func GetDriveTrendSamples(driveID uint) ([]DriveTrendSample, error) {
	if DB == nil || driveID == 0 {
		return nil, nil
	}

	var rows []DriveTrendSample
	err := DB.Table("positions").
		Select("COALESCE(speed, 0) AS speed, COALESCE(power, 0) AS power").
		Where("drive_id = ?", driveID).
		Order("date ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// GetLastChargeUnitPrice 从最近一次已结束且记录了费用的充电中计算单价（元/kWh）
func GetLastChargeUnitPrice(carID int) (*float64, error) {
	if DB == nil {
		return nil, nil
	}

	type priceRow struct {
		Cost              *float64 `gorm:"column:cost"`
		ChargeEnergyAdded float64  `gorm:"column:charge_energy_added"`
	}
	var row priceRow
	err := DB.Table("charging_processes").
		Select("cost, charge_energy_added").
		Where("car_id = ? AND end_date IS NOT NULL AND cost IS NOT NULL AND cost > 0 AND charge_energy_added > 0", carID).
		Order("id DESC").
		Limit(1).
		Take(&row).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	if row.Cost == nil || row.ChargeEnergyAdded <= 0 {
		return nil, nil
	}
	unitPrice := *row.Cost / row.ChargeEnergyAdded
	return &unitPrice, nil
}
