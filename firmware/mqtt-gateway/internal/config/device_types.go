package config

import (
	"encoding/json"
	"fmt"
	"os"
)

type DeviceType struct {
	ID           uint8  `json:"deviceTypeId"`
	Model        string `json:"model"`
	Manufacturer string `json:"manufacturer"`
}

func ReadDeviceTypes(file string) (map[uint8]DeviceType, error) {
	content, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var list []DeviceType
	if err := json.Unmarshal(content, &list); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	types := map[uint8]DeviceType{}
	for _, deviceType := range list {
		types[deviceType.ID] = deviceType
	}
	return types, nil
}
