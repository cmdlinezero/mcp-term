package internal

import (
	"fmt"
	"regexp"
	"time"
)

var timeoutAttr = regexp.MustCompile(`(?:^|\s)timeout=(?:"([^"]*)"|([^\s"]+))(?:\s|$)`)
var interruptAttr = regexp.MustCompile(`(?:^|\s)interrupt=(?:"([^"]*)"|([^\s"]+))(?:\s|$)`)

func parseInterrupt(attrs string, c *LabCommand) error {
	t, i := timeoutAttr.FindStringSubmatch(attrs), interruptAttr.FindStringSubmatch(attrs)
	if (t == nil && regexp.MustCompile(`(?:^|\s)timeout=`).MatchString(attrs)) || (i == nil && regexp.MustCompile(`(?:^|\s)interrupt=`).MatchString(attrs)) {
		return fmt.Errorf("invalid timeout or interrupt attribute")
	}
	if t == nil && i == nil {
		return nil
	}
	if t == nil || (i != nil && i[1]+i[2] != "ctrl-c") || c.File != "" {
		return fmt.Errorf("timeout requires a shell fence; interrupt requires timeout and ctrl-c")
	}
	d, err := time.ParseDuration(t[1] + t[2])
	if err != nil || d <= 0 || d > 24*time.Hour {
		return fmt.Errorf("timeout must be positive and at most 24h")
	}
	if i == nil {
		c.Timeout = d
	} else {
		c.InterruptAfter = d
	}
	return nil
}
