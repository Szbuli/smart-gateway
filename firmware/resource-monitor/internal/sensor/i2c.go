package sensor

import (
	"time"

	"periph.io/x/conn/v3/i2c"
	"periph.io/x/host/v3/sysfs"
)

const (
	i2cBus               = 1
	firstMeasurementTime = 200 * time.Millisecond
)

type I2CSensor struct {
	name       string
	quantities []Quantity
	openBus    func() (i2c.BusCloser, error)
	setUp      func(i2c.Bus) (read func() ([]float64, error), err error)

	bus  i2c.BusCloser
	read func() ([]float64, error)
}

func openI2CBus() (i2c.BusCloser, error) {
	return sysfs.NewI2C(i2cBus)
}

func (s *I2CSensor) Name() string {
	return s.name
}

func (s *I2CSensor) Quantities() []Quantity {
	return s.quantities
}

func (s *I2CSensor) Read() ([]float64, error) {
	values, err := s.readOnce()
	if err != nil {
		values, err = s.readOnce()
	}
	return values, err
}

func (s *I2CSensor) readOnce() ([]float64, error) {
	if s.bus == nil {
		if err := s.open(); err != nil {
			return nil, err
		}
	}
	values, err := s.read()
	if err != nil {
		s.close()
	}
	return values, err
}

func (s *I2CSensor) open() error {
	bus, err := s.openBus()
	if err != nil {
		return err
	}
	s.bus = bus
	if s.read, err = s.setUp(bus); err != nil {
		s.close()
		return err
	}
	time.Sleep(firstMeasurementTime)
	return nil
}

func (s *I2CSensor) close() {
	s.bus.Close()
	s.bus = nil
}
