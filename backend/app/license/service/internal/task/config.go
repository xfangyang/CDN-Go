package task

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	OrderTimeout, CodeTTL, EventRetention time.Duration
	BatchSize                             int
}

func LoadConfig() (Config, error) {
	c := Config{24 * time.Hour, 24 * time.Hour, 90 * 24 * time.Hour, 100}
	for name, dst := range map[string]*time.Duration{"CDN_LICENSE_ORDER_TIMEOUT": &c.OrderTimeout, "CDN_LICENSE_ACTIVATION_CODE_TTL": &c.CodeTTL, "CDN_LICENSE_CHECK_EVENT_RETENTION": &c.EventRetention} {
		if value, ok := os.LookupEnv(name); ok {
			d, err := time.ParseDuration(value)
			if err != nil || d <= 0 {
				return Config{}, fmt.Errorf("invalid %s duration", name)
			}
			*dst = d
		}
	}
	if value, ok := os.LookupEnv("CDN_LICENSE_TASK_BATCH_SIZE"); ok {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 1000 {
			return Config{}, fmt.Errorf("invalid CDN_LICENSE_TASK_BATCH_SIZE")
		}
		c.BatchSize = n
	}
	return c, nil
}
