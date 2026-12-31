package can

import "time"

func Receive(handle func(Message), onError func(error), reconnectDelay time.Duration) {
	receive(openReceiver, handle, onError, reconnectDelay)
}

func receive(open openSocketFunc, handle func(Message), onError func(error), reconnectDelay time.Duration) {
	for {
		onError(receiveUntilError(open, handle))
		time.Sleep(reconnectDelay)
	}
}

func receiveUntilError(open openSocketFunc, handle func(Message)) error {
	socket, err := open()
	if err != nil {
		return err
	}
	defer socket.close()
	for {
		message, err := socket.receive()
		if err != nil {
			return err
		}
		handle(message)
	}
}
