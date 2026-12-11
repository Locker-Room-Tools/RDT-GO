package add

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// HealthcheckTimings overrides only the settings supplied by the caller.
type HealthcheckTimings struct {
	Interval      *string
	Timeout       *string
	StartPeriod   *string
	StartInterval *string
	Retries       *string
}

func (timings HealthcheckTimings) fields() ([]serviceField, error) {
	var fields []serviceField
	for _, field := range []struct {
		key   string
		value *string
	}{
		{"interval", timings.Interval},
		{"timeout", timings.Timeout},
		{"start_period", timings.StartPeriod},
		{"start_interval", timings.StartInterval},
	} {
		if field.value == nil {
			continue
		}
		duration, err := time.ParseDuration(*field.value)
		if err != nil || (duration != 0 && duration < time.Millisecond) {
			return nil, fmt.Errorf("--healthcheck-%s must be zero or a duration of at least 1ms", strings.ReplaceAll(field.key, "_", "-"))
		}
		fields = append(fields, serviceField{field.key, yamlString(duration.String())})
	}
	if timings.Retries != nil {
		count, err := strconv.ParseUint(*timings.Retries, 10, 31)
		if err != nil {
			return nil, errors.New("--healthcheck-retries must be a nonnegative 32-bit integer")
		}
		fields = append(fields, serviceField{"retries", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatUint(count, 10)}})
	}
	return fields, nil
}

func setHealthcheckFields(root, service *yaml.Node, fields []serviceField) error {
	const needsHealthcheck = "healthcheck timing overrides require an enabled healthcheck in the preset"
	healthcheck, err := lookup(service, "healthcheck")
	if err != nil {
		return err
	}
	if healthcheck == nil {
		return errors.New(needsHealthcheck)
	}
	mapping := dereference(healthcheck)
	if mapping.Kind != yaml.MappingNode || mapping.Tag == "!reset" {
		return errors.New(needsHealthcheck)
	}
	var check struct {
		Disable bool      `yaml:"disable"`
		Test    yaml.Node `yaml:"test"`
	}
	if err := mapping.Decode(&check); err != nil {
		return errors.New("cannot read the preset healthcheck")
	}
	var test []string
	disabledByTest := check.Test.Decode(&test) == nil && len(test) > 0 && test[0] == "NONE"
	if check.Disable || disabledByTest {
		return errors.New(needsHealthcheck)
	}

	if mapping == healthcheck && slices.Contains(service.Content, mapping) &&
		mapping.Anchor != "" && referencesAnchor(root, mapping) {
		return errors.New("cannot change the timings of a healthcheck shared by a YAML alias")
	}
	// Copy the mapping before editing so inherited or aliased settings stay intact.
	copy := *mapping
	copy.Anchor = ""
	copy.Content = slices.Clone(mapping.Content)
	for _, field := range fields {
		setMappingField(&copy, field)
	}
	setMappingField(service, serviceField{"healthcheck", &copy})
	return nil
}

// HasProbe checks the rendered service, including parameter-dependent probes.
func HasProbe(fragment []byte) bool {
	root, err := validateFragment(fragment)
	if err != nil {
		return false
	}
	services, err := lookup(root, "services")
	if err != nil {
		return false
	}
	var service map[string]any
	return services.Content[1].Decode(&service) == nil && hasStartupHealthcheck(service)
}
