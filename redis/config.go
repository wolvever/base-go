package redis

import "errors"

type Config struct {
	Host              string
	Port              int
	ConnTimeOut       int
	WriteTimeOut      int
	ReadTimeOut       int
	Retry             int
	Password          string
	PoolSizePerIP     int
	MinIdleConnsPerIP int
	DB                int
}

func (c *Config) check() error {
	if c.Host == "" {
		return errors.New("RedisConfig.Host is empty")
	}
	if c.Port == 0 {
		return errors.New("RedisConfig.Port is empty")
	}
	if c.Password == "" {
		return errors.New("RedisConfig.Password is empty")
	}
	return nil
}
