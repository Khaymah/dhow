package installer

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDoctorHonoursTheCheckSwitchOfItsOwnEnvironment(t *testing.T) {
	f, _ := installedHost(t)
	app, out := newApp(f, "")
	app.DB = fakeDB{}
	app.UpdateCheck = "off"
	_ = app.Doctor(context.Background(), DoctorOptions{})
	assert.Contains(t, out.String(), "The update check is off")
}
