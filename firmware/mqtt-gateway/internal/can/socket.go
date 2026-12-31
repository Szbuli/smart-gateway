package can

type busSocket interface {
	receive() (Message, error)
	send(Message) error
	close()
}

type openSocketFunc func() (busSocket, error)
