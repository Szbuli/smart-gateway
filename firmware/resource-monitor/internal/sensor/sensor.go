package sensor

type Quantity struct {
	ID, Topic, Unit, DeviceClass string

	Smoothed bool
}

type Sensor interface {
	Name() string
	Quantities() []Quantity
	Read() ([]float64, error)
}
