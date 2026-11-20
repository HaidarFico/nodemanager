package logger

type Config struct {
	BufferSize  int
	Level       string
	Development bool
}

func DefaultConfig() Config {
	return Config{
		BufferSize:  1000,
		Level:       "info",
		Development: false,
	}
}
