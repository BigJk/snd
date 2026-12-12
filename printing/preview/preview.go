package preview

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
)

// WindowOpener opens a desktop window showing the given URL.
type WindowOpener interface {
	OpenWindow(url string, width, height int) error
}

type Preview struct {
	Windows WindowOpener
}

func (r *Preview) Name() string {
	return "Preview Printing"
}

func (r *Preview) Description() string {
	return "Instead of printing show a window with the result. No endpoint needed."
}

func (r *Preview) AvailableEndpoints() (map[string]string, error) {
	return map[string]string{
		"Preview Printing": "window",
	}, nil
}

func (r *Preview) Print(printerEndpoint string, image image.Image, data []byte) error {
	if r.Windows == nil {
		return errors.New("not initialized")
	}

	if image == nil {
		return errors.New("image is nil")
	}

	buf := &bytes.Buffer{}
	if err := png.Encode(buf, image); err != nil {
		return err
	}

	height := image.Bounds().Max.Y
	if height < 300 {
		height = 300
	}

	return r.Windows.OpenWindow("data:image/png;base64,"+base64.StdEncoding.EncodeToString(buf.Bytes()), image.Bounds().Max.X+50, height+50)
}
