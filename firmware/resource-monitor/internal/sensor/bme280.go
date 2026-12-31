package sensor

import (
	"encoding/binary"
	"fmt"
	"time"

	"periph.io/x/conn/v3/i2c"
	"periph.io/x/conn/v3/mmr"
	"periph.io/x/conn/v3/physic"
	"periph.io/x/devices/v3/bmxx80"
)

const (
	bme280Address = 0x76

	bme280ChipID         = 0xD0
	bme280ChipIDValue    = 0x60
	bme280MeasureControl = 0xF4
	bme280ModeMask       = 3
	bme280ContinuousMode = 3
)

func NewBME280() *I2CSensor {
	return &I2CSensor{
		name: "bme280",
		quantities: []Quantity{
			{ID: "temperature", Topic: "temperature", Unit: "°C", DeviceClass: "temperature", Smoothed: true},
			{ID: "humidity", Topic: "humidity", Unit: "%", DeviceClass: "humidity", Smoothed: true},
		},
		openBus: openI2CBus,
		setUp:   setUpBME280,
	}
}

func setUpBME280(bus i2c.Bus) (func() ([]float64, error), error) {
	registers := &mmr.Dev8{Conn: &i2c.Dev{Bus: bus, Addr: bme280Address}, Order: binary.LittleEndian}
	chipID, err := registers.ReadUint8(bme280ChipID)
	if err != nil {
		return nil, err
	}
	if chipID != bme280ChipIDValue {
		return nil, fmt.Errorf("the chip is not a BME280, its ID is 0x%X", chipID)
	}
	device, err := bmxx80.NewI2C(bus, bme280Address, &bmxx80.Opts{
		Temperature: bmxx80.O2x,
		Pressure:    bmxx80.O16x,
		Humidity:    bmxx80.O1x,
		Filter:      bmxx80.F16,
		Standby:     500 * time.Millisecond,
	})
	if err != nil {
		return nil, err
	}
	return func() ([]float64, error) {
		control, err := registers.ReadUint8(bme280MeasureControl)
		if err != nil {
			return nil, err
		}
		if control&bme280ModeMask != bme280ContinuousMode {
			return nil, errChipWasReset
		}
		var environment physic.Env
		if err := device.Sense(&environment); err != nil {
			return nil, err
		}
		return []float64{
			environment.Temperature.Celsius(),
			float64(environment.Humidity) / float64(physic.PercentRH),
		}, nil
	}, nil
}
