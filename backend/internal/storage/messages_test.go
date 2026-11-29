package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestReminderMessage(t *testing.T) {
	expires := t0.Add(week)

	// On time: the reminder lead time, even if the timer fired a little late.
	assert.Equal(t, `Your item "Bike frame" expires in 1 day. Please collect it before then.`,
		reminderMessage("Bike frame", t0.Add(6*day), expires))
	assert.Contains(t, reminderMessage("Bike frame", t0.Add(6*day+40*time.Millisecond), expires), "expires in 1 day.")

	// Late but before expiry (no worker for 21 hours): the time actually left.
	assert.Contains(t, reminderMessage("Bike frame", t0.Add(6*day+21*time.Hour), expires), "expires in 3 hours.")
	assert.Contains(t, reminderMessage("Bike frame", t0.Add(6*day+90*time.Minute), expires), "expires in 22 hours 30 minutes.")

	// After expiry: says it was delayed and that the item has already expired.
	assert.Equal(t, `Delayed reminder: your item "Bike frame" has already expired (2 hours ago). Please collect it as soon as possible.`,
		reminderMessage("Bike frame", expires.Add(2*time.Hour), expires))
	assert.Contains(t, reminderMessage("Bike frame", expires, expires), "has already expired (0 seconds ago)")

	// Compressed demo timing: 7 minutes with the reminder 1 minute before.
	demoExpires := t0.Add(7 * time.Minute)
	assert.Contains(t, reminderMessage("Lamp", t0.Add(6*time.Minute), demoExpires), "expires in 1 minute.")
	assert.Contains(t, reminderMessage("Lamp", t0.Add(6*time.Minute+45*time.Second), demoExpires), "expires in 15 seconds.")
	assert.Contains(t, reminderMessage("Lamp", demoExpires.Add(30*time.Second), demoExpires), "has already expired (30 seconds ago)")
}

func TestFormatDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		day:                               "1 day",
		2 * day:                           "2 days",
		day + time.Hour:                   "1 day 1 hour",
		day + 30*time.Second:              "1 day", // rounded to the minute, units adjacent
		day - 20*time.Millisecond:         "1 day",
		23*time.Hour + 59*time.Minute:     "23 hours 59 minutes",
		time.Hour:                         "1 hour",
		90 * time.Minute:                  "1 hour 30 minutes",
		time.Minute:                       "1 minute",
		time.Minute + 30*time.Second:      "1 minute 30 seconds",
		42 * time.Second:                  "42 seconds",
		time.Second:                       "1 second",
		1500 * time.Millisecond:           "2 seconds",
		400 * time.Millisecond:            "0 seconds",
		20*time.Second/7*7 + 0:            "20 seconds",
		(20 * time.Second / 7):            "3 seconds",
		3*time.Hour + 2*time.Minute + 1e9: "3 hours 2 minutes",
	} {
		assert.Equal(t, want, formatDuration(d), d.String())
	}
}
