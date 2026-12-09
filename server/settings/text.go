package settings

import (
	"fmt"
	"time"
)

// FormatDuration renders a pause duration using the localized unit formats.
func (t Text) FormatDuration(d time.Duration) string {
	minutes := int(d.Round(time.Minute) / time.Minute)
	if minutes <= 0 {
		return fmt.Sprintf(t.DurationMinutes, 0)
	}
	if minutes%1440 == 0 {
		return fmt.Sprintf(t.DurationDays, minutes/1440)
	}
	hours := minutes / 60
	mins := minutes % 60
	if hours == 0 {
		return fmt.Sprintf(t.DurationMinutes, mins)
	}
	if mins == 0 {
		return fmt.Sprintf(t.DurationHours, hours)
	}
	return fmt.Sprintf(t.DurationHours, hours) + " " + fmt.Sprintf(t.DurationMinutes, mins)
}
