package main

import (
	"fmt"
	"strings"
	"time"
)

func formatBytes(n float64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for n >= 999.5 && i < len(units)-1 {
		n /= 1000
		i++
	}
	if i < 2 {
		return fmt.Sprintf("%.0f %s", n, units[i])
	}
	return fmt.Sprintf("%.1f %s", n, units[i])
}

func formatTime(d time.Duration) string {
	s := int(d.Round(time.Second).Seconds())
	switch {
	case s < 1:
		return "under 1s"
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm %ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh %dm", s/3600, s%3600/60)
}

func headline(d *Download) string {
	switch d.Status {
	case Done:
		return "Done"
	case Canceled:
		return "Canceled"
	case Paused:
		return "Paused"
	}
	if d.Speed > 0 {
		return formatBytes(d.Speed) + "/s"
	}
	return ""
}

func figures(d *Download, now time.Time) string {
	size := formatBytes(float64(d.Received))
	switch {
	case d.Status == Done && !d.grew:
		return size
	case d.Over():
		return size + " in " + formatTime(d.Took(now))
	case d.Status == Paused:
		return size + " so far"
	}
	return strings.Join([]string{size + " so far", formatTime(d.Took(now))}, " · ")
}
