package config

import (
	"fmt"
	"strings"
)

// AutoUpdateVar overrides [update] auto on one host: a pulled org config
// replaces the file, so a host pins itself here.
const AutoUpdateVar = "DILLODASH_AUTO_UPDATE"

// AutoUpdateEnv reads a DILLODASH_AUTO_UPDATE value: set when it decides
// (0/false/off/no, 1/true/on/yes), an error for any other non-empty
// value, which decides nothing.
func AutoUpdateEnv(v string) (auto, set bool, err error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "":
		return false, false, nil
	case "0", "false", "off", "no":
		return false, true, nil
	case "1", "true", "on", "yes":
		return true, true, nil
	}
	return false, false, fmt.Errorf("%s=%s is not 0 or 1 (off/on, false/true, no/yes): ignored, [update] auto applies", AutoUpdateVar, strings.TrimSpace(v))
}
