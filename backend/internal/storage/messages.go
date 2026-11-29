package storage

import (
	"fmt"
	"strings"
	"time"
)

// Notification texts. Each is built from the workflow clock at the moment it
// is sent (deterministic on replay), so a reminder handled late, because no
// worker was running when it came due, still says something true.

// reminderMessage is the "expiring soon" text, worded from the time actually
// left when it is sent:
//   - on time: "expires in 1 day" (the reminder lead time)
//   - late but before expiry: the time actually left, e.g. "expires in 3 hours"
//   - after expiry: says the reminder was delayed and the item has expired
func reminderMessage(itemName string, now, expiresAt time.Time) string {
	left := expiresAt.Sub(now)
	if left <= 0 {
		return fmt.Sprintf("Delayed reminder: your item %q has already expired (%s ago). Please collect it as soon as possible.",
			itemName, formatDuration(-left))
	}
	return fmt.Sprintf("Your item %q expires in %s. Please collect it before then.", itemName, formatDuration(left))
}

func expiryMessage(itemName string) string {
	return fmt.Sprintf("Your item %q has expired. Please collect it as soon as possible.", itemName)
}

func removalMessage(itemName string) string {
	return fmt.Sprintf("Your item %q was removed from the storage area by an admin.", itemName)
}

// formatDuration renders a duration in words with its two largest units, for
// example "1 day", "23 hours 59 minutes", "1 minute", "42 seconds". Durations
// of an hour or more are rounded to the minute, shorter ones to the second, so
// a timer that fires a few milliseconds late still reads "1 day".
func formatDuration(d time.Duration) string {
	if d >= time.Hour {
		d = d.Round(time.Minute)
	} else {
		d = d.Round(time.Second)
	}
	if d < time.Second {
		return "0 seconds"
	}
	units := []struct {
		size time.Duration
		name string
	}{
		{24 * time.Hour, "day"},
		{time.Hour, "hour"},
		{time.Minute, "minute"},
		{time.Second, "second"},
	}
	var parts []string
	for _, u := range units {
		if len(parts) == 2 {
			break
		}
		n := int64(d / u.size)
		if n == 0 {
			if len(parts) > 0 {
				break // keep units adjacent: "1 day", not "1 day 30 seconds"
			}
			continue
		}
		d -= time.Duration(n) * u.size
		if n == 1 {
			parts = append(parts, "1 "+u.name)
		} else {
			parts = append(parts, fmt.Sprintf("%d %ss", n, u.name))
		}
	}
	return strings.Join(parts, " ")
}
