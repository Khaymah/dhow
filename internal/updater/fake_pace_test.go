package updater

import "time"

func (w *world) Heartbeat() error {
	w.beats++
	return nil
}

func (w *world) ReadPace() (time.Time, error) {
	return w.pace, w.step("Store.ReadPace", false)
}

func (w *world) WritePace(at time.Time) error {
	if err := w.step("Store.WritePace", true); err != nil {
		return err
	}
	w.pace = at
	return nil
}
