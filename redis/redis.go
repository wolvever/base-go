package redis

import (
	redis "github.com/go-redis/redis/v8"
)

type Redis = redis.Client

var defaultRedis *Redis

func DefaultRedis() *Redis {
	return defaultRedis
}

func SetDefaultRedis(redisClient *Redis) {
	defaultRedis = redisClient
}

func SetDefaultRedisWithConfig(config *Config) error {
	var err error
	defaultRedis, err = NewRedis(config)
	return err
}

func NewRedis(config *Config) (*Redis, error) {
	client := redis.NewClient(nil)
	return client, nil
}
