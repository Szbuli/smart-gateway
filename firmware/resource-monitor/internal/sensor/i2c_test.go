package sensor

import (
	"errors"
	"math"
	"slices"
	"testing"

	"periph.io/x/conn/v3/i2c"
	"periph.io/x/conn/v3/physic"
)

type fakeChip struct {
	address   uint16
	wordSize  int
	registers [256][]byte
	written   []byte
	broken    bool
	closed    int
}

func (c *fakeChip) String() string { return "fake" }

func (c *fakeChip) SetSpeed(physic.Frequency) error { return nil }

func (c *fakeChip) Close() error {
	c.closed++
	return nil
}

func (c *fakeChip) Tx(address uint16, w, r []byte) error {
	if c.broken || address != c.address {
		return errors.New("no answer")
	}
	if len(r) == 0 {
		c.written = append(c.written, w...)
		for i := 0; i < len(w); i += 1 + c.wordSize {
			c.registers[w[i]] = slices.Clone(w[i+1 : i+1+c.wordSize])
		}
		return nil
	}
	for i := 0; i < len(r); {
		value := c.registers[int(w[0])+i]
		if value == nil {
			value = make([]byte, c.wordSize)
		}
		i += copy(r[i:], value)
	}
	return nil
}

func (c *fakeChip) connect(sensor *I2CSensor) *I2CSensor {
	sensor.openBus = func() (i2c.BusCloser, error) { return c, nil }
	return sensor
}

func newFakeINA219() *fakeChip {
	chip := &fakeChip{address: 0x40, wordSize: 2}
	chip.registers[ina219BusVoltage] = []byte{0x65, 0x92}
	chip.registers[ina219Current] = []byte{0x0B, 0xB8}
	chip.registers[ina219Power] = []byte{0x07, 0xD0}
	return chip
}

func TestINA219(t *testing.T) {
	chip := newFakeINA219()
	sensor := chip.connect(NewINA219())
	expectValues(t, sensor, 13.0, 0.3, 4)
	if want := string([]byte{ina219Calibration, 0x10, 0x00, ina219Config, 0x1F, 0xFF}); string(chip.written) != want {
		t.Errorf("wrote % x, expected % x", chip.written, want)
	}

	chip.registers[ina219Current] = []byte{0xFF, 0xF6}
	expectValues(t, sensor, 13.0, -0.001, 4)
}

func setBytes(chip *fakeChip, register int, values ...byte) {
	for i, value := range values {
		chip.registers[register+i] = []byte{value}
	}
}

func newFakeBME280() *fakeChip {
	chip := &fakeChip{address: 0x76, wordSize: 1}
	setBytes(chip, 0xD0, 0x60)
	setBytes(chip, 0x88, 0x70, 0x6B, 0x43, 0x67, 0x18, 0xFC)
	setBytes(chip, 0xA1, 75)
	setBytes(chip, 0xE1, 0x6A, 0x01, 0, 313>>4, 313&0xF|(50&0xF)<<4, 50>>4, 30)
	setBytes(chip, 0xFA, 0x7E, 0xED, 0x00)
	setBytes(chip, 0xFD, 0x6D, 0x60)
	return chip
}

func TestBME280(t *testing.T) {
	chip := newFakeBME280()
	values, err := chip.connect(NewBME280()).Read()
	if err != nil {
		t.Fatal(err)
	}
	// Temperature: example of the Bosch data sheet. Humidity: result of the floating point formula there.
	for i, want := range []float64{25.08, 43.859} {
		if math.Abs(values[i]-want) > 0.01 {
			t.Errorf("read %v, expected %v", values[i], want)
		}
	}
	configuration := chip.written[len(chip.written)-6:]
	if want := []byte{0xF2, 0x01, 0xF5, 0x90, 0xF4, 0x57}; string(configuration) != string(want) {
		t.Errorf("wrote % x, expected % x", configuration, want)
	}
}

func TestI2CSensorsRecover(t *testing.T) {
	for name, create := range map[string]func() (*fakeChip, *I2CSensor){
		"ina219": func() (*fakeChip, *I2CSensor) { return newFakeINA219(), NewINA219() },
		"bme280": func() (*fakeChip, *I2CSensor) { return newFakeBME280(), NewBME280() },
	} {
		t.Run(name, func(t *testing.T) {
			chip, sensor := create()
			chip.connect(sensor)
			read := func(works bool, closed int) {
				t.Helper()
				if _, err := sensor.Read(); (err == nil) != works {
					t.Errorf("error is %v", err)
				}
				if chip.closed != closed {
					t.Errorf("the bus was closed %d times, expected %d", chip.closed, closed)
				}
			}
			chip.broken = true
			read(false, 2)
			chip.broken = false
			read(true, 2)
			chip.broken = true
			read(false, 4)
			chip.broken = false
			read(true, 4)
		})
	}
}

func TestErrorsInEveryRegister(t *testing.T) {
	for _, test := range []struct {
		chip      func() *fakeChip
		sensor    func() *I2CSensor
		registers []byte
	}{
		{newFakeINA219, NewINA219, []byte{ina219Calibration, ina219BusVoltage, ina219Current, ina219Power}},
		{newFakeBME280, NewBME280, []byte{bme280ChipID, 0x88, 0xF7}},
	} {
		for _, register := range test.registers {
			sensor := test.sensor()
			sensor.openBus = func() (i2c.BusCloser, error) { return &registerFault{test.chip(), register, false}, nil }
			if values, err := sensor.Read(); err == nil {
				t.Errorf("%s register 0x%X: read %v", sensor.Name(), register, values)
			}
		}
	}
	for _, test := range []registerFault{{newFakeINA219(), ina219Config, true}, {newFakeBME280(), bme280MeasureControl, true}} {
		sensor := map[int]func() *I2CSensor{2: NewINA219, 1: NewBME280}[test.wordSize]()
		sensor.openBus = func() (i2c.BusCloser, error) { return &test, nil }
		if values, err := sensor.Read(); err == nil {
			t.Errorf("%s: read %v", sensor.Name(), values)
		}
	}
}

func TestResetChipsAreSetUpAgain(t *testing.T) {
	for name, test := range map[string]struct {
		chip     *fakeChip
		sensor   *I2CSensor
		register int
		reset    []byte
	}{
		"ina219": {newFakeINA219(), NewINA219(), ina219Config, []byte{0x39, 0x9F}},
		"bme280": {newFakeBME280(), NewBME280(), bme280MeasureControl, []byte{0x00}},
	} {
		t.Run(name, func(t *testing.T) {
			sensor := test.chip.connect(test.sensor)
			if _, err := sensor.Read(); err != nil {
				t.Fatal(err)
			}
			setUp := string(test.chip.written)
			test.chip.written = nil
			test.chip.registers[test.register] = test.reset
			if values, err := sensor.read(); err != errChipWasReset {
				t.Errorf("read %v, %v", values, err)
			}
			if _, err := sensor.Read(); err != nil {
				t.Error(err)
			}
			if string(test.chip.written) != setUp {
				t.Errorf("wrote % x, expected % x", test.chip.written, setUp)
			}
		})
	}
}

func TestBMP280IsRejected(t *testing.T) {
	chip := newFakeBME280()
	setBytes(chip, bme280ChipID, 0x58)
	if values, err := chip.connect(NewBME280()).Read(); err == nil {
		t.Errorf("read %v", values)
	}
}

type registerFault struct {
	*fakeChip
	register byte
	readOnly bool
}

func (f *registerFault) Tx(address uint16, w, r []byte) error {
	if w[0] == f.register && (len(r) > 0 || !f.readOnly) {
		return errors.New("no answer")
	}
	return f.fakeChip.Tx(address, w, r)
}

func TestMissingBus(t *testing.T) {
	sensor := NewINA219()
	sensor.openBus = func() (i2c.BusCloser, error) { return nil, errors.New("no bus") }
	if _, err := sensor.Read(); err == nil {
		t.Error("read without a bus")
	}
}
