package syncer

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// Custom schedules use a locale-independent minute duration, e.g. "17m".
func CustomMinutes(f string) int {
	value, ok := strings.CutSuffix(f, "m")
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > int((1<<63-1)/time.Minute) || strconv.Itoa(n) != value {
		return 0
	}
	return n
}

var invalidMinutes = errors.New("请输入大于 0 的整数分钟数。")

func validFrequency(f string) bool {
	switch f {
	case "手动", "仅执行一次":
		return true
	}
	return interval(f) > 0
}

func interval(f string) time.Duration {
	switch f {
	case "自动":
		return 5 * time.Minute
	case "每 15 分钟":
		return 15 * time.Minute
	case "每小时":
		return time.Hour
	}
	return time.Duration(CustomMinutes(f)) * time.Minute
}

// A single timer serves all folders. No timer is active if no task is due.
func (s *Service) Schedule() {
	if Mobile {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reschedule != nil {
		return
	}
	s.reschedule = make(chan struct{}, 1)
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		timer := time.NewTimer(0)
		defer timer.Stop()
		for {
			select {
			case <-s.quit:
				return
			case <-s.reschedule:
			case <-timer.C:
			}
			next := s.runDue(time.Now())
			if next.IsZero() {
				timer.Stop()
			} else {
				timer.Reset(time.Until(next))
			}
		}
	}()
}

// Called with s.mu held. Recalculate once even if several tasks finish together.
func (s *Service) wakeScheduler() {
	select {
	case s.reschedule <- struct{}{}:
	default:
	}
}

func (s *Service) runDue(now time.Time) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	var next time.Time
	for _, t := range s.tasks {
		d := interval(t.Frequency)
		if t.Locked || d == 0 {
			continue
		}
		var due time.Time
		switch t.State {
		case "ok":
			due = time.Unix(t.Updated, 0).Add(d)
		case "error":
			// Retry from the last attempt after 1, 2, 4... minutes, at
			// most the folder's interval, as rclone bisync --resilient
			// lets the next scheduled run retry.
			due = time.Unix(t.Attempted, 0).Add(min(d, time.Minute<<min(max(t.Failures-1, 0), 20)))
		default:
			continue
		}
		if !due.After(now) {
			_ = s.startLocked(t.ID, "", "")
		} else if next.IsZero() || due.Before(next) {
			next = due
		}
	}
	return next
}
