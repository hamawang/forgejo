package lfs

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// See https://github.com/git-lfs/git-lfs/blob/main/docs/proposals/ssh_adapter.md

type OidLine struct {
    Oid string
	Size int
	Args map[string]string
}

func GetCapabilityAdvertisement() []byte {
	return []byte("version=1\n")
}

func CheckVersionCommand(c []byte) bool {
	return bytes.Equal(c, []byte("version 1\n"))
}

func parseArgs(arguments map[string]string, t string) error {
	key, value, found := strings.Cut(t, "=")
	if !found {
		return fmt.Errorf("Error parsing batch request arguments %q: expected \"key=value\"", t)
	}
	arguments[key] = value
	return nil
}

func ParseBatchRequest(req [][]byte) (map[string]string, []OidLine, error) {
	arguments := make(map[string]string)
	var oidLines []OidLine
	parsingArgs := true
	for _, packet := range req {
		if packet == nil {
			parsingArgs = false
			continue
		}
		packetStr := string(packet[:len(packet) - 1])
		if parsingArgs {
			if err := parseArgs(arguments, packetStr); err != nil {
				return arguments, oidLines, err
			}
		} else {
			values := strings.Split(packetStr, " ")
			if len(values) < 2 {
				return arguments, oidLines, fmt.Errorf("Error parsing batch request oid %q: expected \"oid size *[key=value]\"", string(packet))
			}
			size, err := strconv.Atoi(values[1])
			if err != nil {
				return arguments, oidLines, fmt.Errorf("Error parsing batch request oid's size: %q", values[1])
			}
			args := make(map[string]string)
			if len(values) > 2 {
				if err := parseArgs(args, string(values[2])); err != nil {
					return arguments, oidLines, err
				}
			}
			oidLines = append(oidLines,
				OidLine{
					Oid: values[0],
					Size: size,
					Args: args,
			})
		}
	}
	return arguments, oidLines, nil
}

func ParseGetObjectRequest(req [][]byte) (map[string]string, []OidLine, error) {
	arguments := make(map[string]string)
	var oidLines []OidLine
	parsingArgs := true
	for _, packet := range req {
		if packet == nil {
			parsingArgs = false
			continue
		}
		packetStr := string(packet[:len(packet) - 1])
		if parsingArgs {
			if err := parseArgs(arguments, packetStr); err != nil {
				return arguments, oidLines, err
			}
		} else {
			values := strings.Split(packetStr, " ")
			if len(values) < 2 {
				return arguments, oidLines, fmt.Errorf("Error parsing batch request oid %q: expected \"oid size *[key=value]\"", string(packet))
			}
			size, err := strconv.Atoi(values[1])
			if err != nil {
				return arguments, oidLines, fmt.Errorf("Error parsing batch request oid's size: %q", values[1])
			}
			args := make(map[string]string)
			if len(values) > 2 {
				if err := parseArgs(args, string(values[2])); err != nil {
					return arguments, oidLines, err
				}
			}
			oidLines = append(oidLines,
				OidLine{
					Oid: values[0],
					Size: size,
					Args: args,
			})
		}
	}
	return arguments, oidLines, nil
}
