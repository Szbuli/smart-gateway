package sensor

import "github.com/warthog618/go-gpiocdev"

const gpioChip = "gpiochip0"

func openTamperPin(onEdge func()) (inputPin, error) {
	return requestPin(gpioChip, tamperPin, onEdge)
}

func requestPin(chip string, offset int, onEdge func()) (inputPin, error) {
	pin, err := gpiocdev.RequestLine(chip, offset,
		gpiocdev.WithConsumer("resource-monitor"),
		gpiocdev.AsInput,
		gpiocdev.WithBiasDisabled,
		gpiocdev.WithBothEdges,
		gpiocdev.WithEventHandler(func(gpiocdev.LineEvent) { onEdge() }))
	if err != nil {
		return nil, err
	}
	return pin, nil
}
