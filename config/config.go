package config

import (
	"errors"
	"fmt"
	"strings"
	"vqlite/logging"
	"vqlite/utils"
	"vqlite/utils/conc"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/spf13/viper"
)

var GlobalConfig *Config

type ServiceConfig struct {
	Host                   string `mapstructure:"host"`
	Port                   int    `mapstructure:"port"`
	GrpcPort               int    `mapstructure:"grpcPort"`
	RunMode                string `mapstructure:"runMode"`
	DataPath               string `mapstructure:"dataPath"`
	SegmentVectorMaxSize   int64  `mapstructure:"segmentVectorMaxSize"`
	SegmentLoadConcurrency int    `mapstructure:"segmentLoadConcurrency"`
	CGOSearchPoolSize      int    `mapstructure:"cgoSearchPoolSize"`
	CGODynamicPoolSize     int    `mapstructure:"cgoDynamicPoolSize"`
}

type LoggingConfig struct {
	ConsoleLoggingEnabled bool   `mapstructure:"consoleLoggingEnabled"`
	EncodeLogsAsJson      bool   `mapstructure:"encodeLogsAsJson"`
	FileLoggingEnabled    bool   `mapstructure:"fileLoggingEnabled"`
	Directory             string `mapstructure:"directory"`
	Filename              string `mapstructure:"filename"`
	MaxSize               int    `mapstructure:"maxSize"`
	MaxBackups            int    `mapstructure:"maxBackups"`
	MaxAge                int    `mapstructure:"maxAge"`
}

type Config struct {
	ServiceConfig ServiceConfig `mapstructure:"serviceConfig"`
	LoggingConfig LoggingConfig `mapstructure:"loggingConfig"`
}

func init() {
	cfg, err := Load()
	if err != nil {
		log.Fatal().Err(err).Msg("load config")
	}
	applyConfig(cfg)
}

func Load() (*Config, error) {
	reader := viper.New()
	configureReader(reader)
	setDefaults(reader)

	if err := reader.ReadInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if !errors.As(err, &notFound) {
			return nil, fmt.Errorf("read config file: %w", err)
		}
	}

	var cfg Config
	if err := reader.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config file: %w", err)
	}
	normalizeConfig(&cfg)
	return &cfg, nil
}

func configureReader(reader *viper.Viper) {
	reader.AddConfigPath(".")
	reader.AddConfigPath("..")
	reader.AddConfigPath("../..")
	reader.SetConfigName("vqlite")
	reader.AutomaticEnv()
	reader.SetEnvPrefix("VQLITE")
	replacer := strings.NewReplacer(".", "_")
	reader.SetEnvKeyReplacer(replacer)
}

func applyConfig(cfg *Config) {
	GlobalConfig = cfg

	logging.InitLogger(cfg.LoggingConfig.ToLoggerConfig())

	zerolog.SetGlobalLevel(zerolog.InfoLevel)

	if GlobalConfig.ServiceConfig.RunMode == "debug" {
		zerolog.SetGlobalLevel(zerolog.DebugLevel)
	}

	// Ensure DataPath is set and exists
	if err := utils.CreateDirPath(GlobalConfig.ServiceConfig.DataPath); err != nil {
		log.Fatal().Msgf("cannot create or access dataPath: %s, err: %v", GlobalConfig.ServiceConfig.DataPath, err)
	}
	conc.ConfigureCGOPools(GlobalConfig.ServiceConfig.CGOSearchPoolSize, GlobalConfig.ServiceConfig.CGODynamicPoolSize)
	log.Info().Str("host", GlobalConfig.ServiceConfig.Host).Int("httpPort", GlobalConfig.ServiceConfig.Port).Int("grpcPort", GlobalConfig.ServiceConfig.GrpcPort).Msg("service ports configured")
	log.Info().Int("segmentLoadConcurrency", GlobalConfig.ServiceConfig.SegmentLoadConcurrency).Msg("segment load concurrency configured")
	log.Info().Int("searchPoolSize", GlobalConfig.ServiceConfig.CGOSearchPoolSize).Int("dynamicPoolSize", GlobalConfig.ServiceConfig.CGODynamicPoolSize).Msg("cgo pool settings applied")
	log.Info().Bool("fileLoggingEnabled", GlobalConfig.LoggingConfig.FileLoggingEnabled).Str("logDirectory", GlobalConfig.LoggingConfig.Directory).Str("logFilename", GlobalConfig.LoggingConfig.Filename).Msg("logging settings applied")
	log.Info().Msgf("using dataPath: %s", GlobalConfig.ServiceConfig.DataPath)
}

func setDefaults(reader *viper.Viper) {
	defaultLogging := logging.DefaultConfig()
	reader.SetDefault("serviceConfig.host", "0.0.0.0")
	reader.SetDefault("serviceConfig.port", 8880)
	reader.SetDefault("serviceConfig.grpcPort", 0)
	reader.SetDefault("serviceConfig.runMode", "debug")
	reader.SetDefault("serviceConfig.dataPath", "data")
	reader.SetDefault("serviceConfig.segmentVectorMaxSize", 10000000)
	reader.SetDefault("serviceConfig.segmentLoadConcurrency", 4)
	reader.SetDefault("serviceConfig.cgoSearchPoolSize", 0)
	reader.SetDefault("serviceConfig.cgoDynamicPoolSize", 0)

	reader.SetDefault("loggingConfig.consoleLoggingEnabled", defaultLogging.ConsoleLoggingEnabled)
	reader.SetDefault("loggingConfig.encodeLogsAsJson", defaultLogging.EncodeLogsAsJson)
	reader.SetDefault("loggingConfig.fileLoggingEnabled", defaultLogging.FileLoggingEnabled)
	reader.SetDefault("loggingConfig.directory", defaultLogging.Directory)
	reader.SetDefault("loggingConfig.filename", defaultLogging.Filename)
	reader.SetDefault("loggingConfig.maxSize", defaultLogging.MaxSize)
	reader.SetDefault("loggingConfig.maxBackups", defaultLogging.MaxBackups)
	reader.SetDefault("loggingConfig.maxAge", defaultLogging.MaxAge)
}

func normalizeConfig(cfg *Config) {
	if strings.TrimSpace(cfg.ServiceConfig.Host) == "" {
		cfg.ServiceConfig.Host = "0.0.0.0"
	}
	if cfg.ServiceConfig.Port <= 0 {
		cfg.ServiceConfig.Port = 8880
	}
	if cfg.ServiceConfig.GrpcPort <= 0 {
		cfg.ServiceConfig.GrpcPort = cfg.ServiceConfig.Port + 1
	}
	if strings.TrimSpace(cfg.ServiceConfig.RunMode) == "" {
		cfg.ServiceConfig.RunMode = "debug"
	}
	if cfg.ServiceConfig.SegmentVectorMaxSize < 10000 {
		cfg.ServiceConfig.SegmentVectorMaxSize = 10000
	}
	if cfg.ServiceConfig.SegmentLoadConcurrency < 1 {
		cfg.ServiceConfig.SegmentLoadConcurrency = 4
	}
	if cfg.ServiceConfig.CGOSearchPoolSize < 0 {
		cfg.ServiceConfig.CGOSearchPoolSize = 0
	}
	if cfg.ServiceConfig.CGODynamicPoolSize < 0 {
		cfg.ServiceConfig.CGODynamicPoolSize = 0
	}
	if strings.TrimSpace(cfg.ServiceConfig.DataPath) == "" {
		cfg.ServiceConfig.DataPath = "data"
	}

	defaultLogging := logging.DefaultConfig()
	if strings.TrimSpace(cfg.LoggingConfig.Directory) == "" {
		cfg.LoggingConfig.Directory = defaultLogging.Directory
	}
	if strings.TrimSpace(cfg.LoggingConfig.Filename) == "" {
		cfg.LoggingConfig.Filename = defaultLogging.Filename
	}
	if cfg.LoggingConfig.MaxSize <= 0 {
		cfg.LoggingConfig.MaxSize = defaultLogging.MaxSize
	}
	if cfg.LoggingConfig.MaxBackups <= 0 {
		cfg.LoggingConfig.MaxBackups = defaultLogging.MaxBackups
	}
	if cfg.LoggingConfig.MaxAge <= 0 {
		cfg.LoggingConfig.MaxAge = defaultLogging.MaxAge
	}
}

func GetSegmentLoadConcurrency() int {
	if GlobalConfig == nil || GlobalConfig.ServiceConfig.SegmentLoadConcurrency < 1 {
		return 4
	}
	return GlobalConfig.ServiceConfig.SegmentLoadConcurrency
}

func (c LoggingConfig) ToLoggerConfig() logging.Config {
	return logging.Config{
		ConsoleLoggingEnabled: c.ConsoleLoggingEnabled,
		EncodeLogsAsJson:      c.EncodeLogsAsJson,
		FileLoggingEnabled:    c.FileLoggingEnabled,
		Directory:             c.Directory,
		Filename:              c.Filename,
		MaxSize:               c.MaxSize,
		MaxBackups:            c.MaxBackups,
		MaxAge:                c.MaxAge,
	}
}

func UpdateSegmentVectorMaxSize(size int64) {
	if size < 10000 {
		log.Warn().Int64("size", size).Msg("UpdateSegmentVectorMaxSize: size too small, ignoring or setting to min?")
		// Or just enforce min
		size = 10000
	}
	GlobalConfig.ServiceConfig.SegmentVectorMaxSize = size
	log.Info().Int64("new_size", size).Msg("SegmentVectorMaxSize updated")
}
