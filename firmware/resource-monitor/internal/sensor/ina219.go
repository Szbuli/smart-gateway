package sensor

import (
	"encoding/binary"
	"errors"

	"periph.io/x/conn/v3/i2c"
	"periph.io/x/conn/v3/mmr"
)

const (
	ina219Address = 0x40

	ina219Config      = 0x00
	ina219BusVoltage  = 0x02
	ina219Power       = 0x03
	ina219Current     = 0x04
	ina219Calibration = 0x05

	ina219Range16V         = 0 << 13
	ina219Gain320mV        = 3 << 11
	ina219BusAverage128    = 0xF << 7
	ina219ShuntAverage128  = 0xF << 3
	ina219ContinuousMode   = 7
	ina219ConfigValue      = ina219Range16V | ina219Gain320mV | ina219BusAverage128 | ina219ShuntAverage128 | ina219ContinuousMode
	ina219CalibrationValue = 4096 // 0.1 ohm shunt resistor, 0.1 mA per bit

	ina219VoltsPerBit = 0.004
	ina219AmpsPerBit  = 0.0001
	ina219WattsPerBit = 0.002
)

var errChipWasReset = errors.New("the chip lost its settings")

func NewINA219() *I2CSensor {
	return &I2CSensor{
		name: "ina219",
		quantities: []Quantity{
			{ID: "voltage", Topic: "voltage", Unit: "V", DeviceClass: "voltage", Smoothed: true},
			{ID: "current", Topic: "current", Unit: "A", DeviceClass: "current", Smoothed: true},
			{ID: "power", Topic: "power", Unit: "W", DeviceClass: "power", Smoothed: true},
		},
		openBus: openI2CBus,
		setUp:   setUpINA219,
	}
}

func setUpINA219(bus i2c.Bus) (func() ([]float64, error), error) {
	device := &mmr.Dev8{Conn: &i2c.Dev{Bus: bus, Addr: ina219Address}, Order: binary.BigEndian}
	if err := device.WriteUint16(ina219Calibration, ina219CalibrationValue); err != nil {
		return nil, err
	}
	if err := device.WriteUint16(ina219Config, ina219ConfigValue); err != nil {
		return nil, err
	}
	return func() ([]float64, error) { return readINA219(device) }, nil
}

func readINA219(device *mmr.Dev8) ([]float64, error) {
	config, err := device.ReadUint16(ina219Config)
	if err != nil {
		return nil, err
	}
	if config != ina219ConfigValue {
		return nil, errChipWasReset
	}
	voltage, err := device.ReadUint16(ina219BusVoltage)
	if err != nil {
		return nil, err
	}
	current, err := device.ReadUint16(ina219Current)
	if err != nil {
		return nil, err
	}
	power, err := device.ReadUint16(ina219Power)
	if err != nil {
		return nil, err
	}
	return []float64{
		float64(voltage>>3) * ina219VoltsPerBit,
		float64(int16(current)) * ina219AmpsPerBit,
		float64(power) * ina219WattsPerBit,
	}, nil
}
