package analyzer

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"go.yaml.in/yaml/v4"
)

// Config controls diagnostics emitted by the analyzer.
type Config struct {
	Tests  bool
	Ignore IgnoreConfig
}

// IgnoreConfig controls diagnostics about ignore directives.
type IgnoreConfig struct {
	MissingReason string
}

// rawConfig mirrors the YAML file. Pointers distinguish omitted keys.
type rawConfig struct {
	Tests  *bool           `yaml:"tests"`
	Ignore rawIgnoreConfig `yaml:"ignore"`
}

type rawIgnoreConfig struct {
	MissingReason *string `yaml:"missing-reason"`
}

// Values accepted by ignore.missing-reason.
const (
	configMissingReasonOff = "off"
	//declscope:shared // ignore.go reports ignore directives without a reason
	configMissingReasonError = "error"
)

var configPath string

// registerConfigFlag adds the flag to Analyzer.Flags, so that both the
// standalone command and go vet -vettool pass it through the analysis driver.
//
//declscope:shared // analyzer.go registers it on Analyzer
func registerConfigFlag(flags *flag.FlagSet) {
	flags.StringVar(&configPath, "config", "", "path to a govo YAML configuration file")
}

func defaultConfig() Config {
	return Config{
		Tests:  true,
		Ignore: IgnoreConfig{MissingReason: configMissingReasonOff},
	}
}

// configCacheKey identifies a configuration source. explicit is part of the
// key because a missing file is an error only when -config names it.
type configCacheKey struct {
	path     string
	explicit bool
}

// configCache maps each configCacheKey to a function that reads the
// configuration on its first call. The standalone command then reads it once
// rather than once per package. Passes may run concurrently.
var configCache sync.Map

// loadConfig reads configuration relative to this process's working
// directory. go vet starts its vettool once per package in that package's
// directory, so an explicit relative -config path is resolved there too.
// The result, or the error, is cached by the resolved absolute path, so
// resolution is unaffected by the cache.
//
//declscope:shared // analyzer.go loads it for each package
func loadConfig() (Config, error) {
	path := configPath

	explicit := path != ""
	if !explicit {
		path = ".govo.yaml"
	}

	path, err := filepath.Abs(path)
	if err != nil {
		return Config{}, fmt.Errorf("resolve config path: %w", err)
	}

	read, _ := configCache.LoadOrStore(
		configCacheKey{path: path, explicit: explicit},
		sync.OnceValues(func() (Config, error) { return readConfig(path, explicit) }),
	)

	return read.(func() (Config, error))()
}

func readConfig(path string, explicit bool) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !explicit {
			return defaultConfig(), nil
		}

		return Config{}, fmt.Errorf("read config %q: %w", path, err)
	}

	config, err := decodeConfig(data)
	if err != nil {
		return Config{}, fmt.Errorf("parse config %q: %w", path, err)
	}

	return config, nil
}

func decodeConfig(data []byte) (Config, error) {
	config := defaultConfig()

	var raw rawConfig

	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	if err := decoder.Decode(&raw); err != nil {
		if errors.Is(err, io.EOF) {
			return config, nil
		}

		return Config{}, err
	}

	var extra any
	if err := decoder.Decode(&extra); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, err
	} else if err == nil {
		return Config{}, errors.New("multiple YAML documents are not supported")
	}

	if raw.Tests != nil {
		config.Tests = *raw.Tests
	}

	if raw.Ignore.MissingReason != nil {
		config.Ignore.MissingReason = *raw.Ignore.MissingReason
	}

	switch config.Ignore.MissingReason {
	case configMissingReasonOff, configMissingReasonError:
	default:
		return Config{}, errors.New("ignore.missing-reason must be off or error")
	}

	return config, nil
}
