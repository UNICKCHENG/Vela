package syncer

import (
	"time"
)

const ActivityWeeks = 18

// Activity is immutable once exposed through Status. Progress updates can
// reuse the same snapshot until a transfer actually changes a file.
type Activity struct{ Days map[string]int }

func (t *Task) recordChanges(now time.Time, count int) {
	if count <= 0 {
		return
	}
	days := make(map[string]int)
	if t.Activity != nil {
		first := now.AddDate(0, 0, 1-ActivityWeeks*7).Format(time.DateOnly)
		for day, n := range t.Activity.Days {
			if day >= first {
				days[day] = n
			}
		}
	}
	days[now.Format(time.DateOnly)] += count
	t.Activity = &Activity{Days: days}
}
