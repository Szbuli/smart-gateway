package canota

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

const maxImageSize = 30 * 1024

type Package struct {
	Name       string
	Version    string
	DeviceType uint8
	Images     [2][]byte `json:"-"`
}

func ReadPackage(content []byte) (Package, error) {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return Package{}, err
	}
	var result Package
	manifest, err := readFile(archive, "manifest.json")
	if err != nil {
		return Package{}, err
	}
	if err := json.Unmarshal(manifest, &result); err != nil {
		return Package{}, err
	}
	for slot, name := range []string{"slot_a.bin", "slot_b.bin"} {
		if result.Images[slot], err = readFile(archive, name); err != nil {
			return Package{}, err
		}
	}
	return result, nil
}

func readFile(archive *zip.Reader, name string) ([]byte, error) {
	file, err := archive.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxImageSize+1))
	if err == nil && len(content) > maxImageSize {
		err = fmt.Errorf("%s is too large", name)
	}
	return content, err
}
