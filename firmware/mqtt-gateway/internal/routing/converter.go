package routing

import (
	"encoding/binary"
	"fmt"
	"strconv"
)

type converter struct {
	size   int
	toMQTT func(data []byte) string
	toCAN  func(payload string) ([]byte, error)
}

var converters = map[string]converter{
	"uint8ToOnOff": {
		size: 1,
		toMQTT: func(data []byte) string {
			if data[0] == 0 {
				return "OFF"
			}
			return "ON"
		},
		toCAN: func(payload string) ([]byte, error) {
			switch payload {
			case "ON":
				return []byte{1}, nil
			case "OFF":
				return []byte{0}, nil
			}
			return nil, fmt.Errorf("%q is not ON or OFF", payload)
		},
	},
	"uint8ToNumber": {
		size:   1,
		toMQTT: func(data []byte) string { return strconv.Itoa(int(data[0])) },
		toCAN: func(payload string) ([]byte, error) {
			number, err := strconv.ParseUint(payload, 10, 8)
			return []byte{byte(number)}, err
		},
	},
	"uint16ToNumber": {
		size:   2,
		toMQTT: func(data []byte) string { return strconv.Itoa(int(binary.BigEndian.Uint16(data))) },
		toCAN: func(payload string) ([]byte, error) {
			number, err := strconv.ParseUint(payload, 10, 16)
			return binary.LittleEndian.AppendUint16(nil, uint16(number)), err
		},
	},
	"uint64ToNumber": {
		size:   8,
		toMQTT: func(data []byte) string { return strconv.FormatInt(int64(binary.BigEndian.Uint64(data)), 10) },
		toCAN: func(payload string) ([]byte, error) {
			number, err := strconv.ParseInt(payload, 10, 64)
			return binary.BigEndian.AppendUint64(nil, uint64(number)), err
		},
	},
}
