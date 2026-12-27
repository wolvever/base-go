package db

import (
	"database/sql/driver"
	"fmt"
	"time"
)

type UTCTime struct {
	time.Time
}

func (t UTCTime) Value() (driver.Value, error) {
	var zeroTime time.Time
	if t.Time.UnixNano() == zeroTime.UnixNano() {
		return nil, nil
	}
	return t.Time, nil
}

func (t *UTCTime) Scan(v interface{}) error {
	if value, ok := v.(time.Time); ok {
		*t = UTCTime{Time: value.UTC()}
		return nil
	}
	return fmt.Errorf("can not convert %v to timestamp", v)
}
