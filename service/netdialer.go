package service

import (
	"fmt"
	"net"
	"strings"
	"time"
)

// net_dialer is an internal helper that abstracts TCP connectivity checks.
// Keeping it separate makes the Kafka health check testable by swapping
// the dialer in tests without touching the real net package.
type net_dialer struct {
	// dialFunc can be replaced in tests
	dialFunc func(network, address string, timeout time.Duration) (net.Conn, error)
}

// check attempts a TCP connection to the first address in a comma-separated
// bootstrap servers string (e.g. "kafka1:9092,kafka2:9092").
func (d *net_dialer) check(bootstrapServers string, timeout time.Duration) error {
	// Use real net.DialTimeout by default
	dial := d.dialFunc
	if dial == nil {
		dial = func(network, address string, timeout time.Duration) (net.Conn, error) {
			return net.DialTimeout(network, address, timeout)
		}
	}

	// Take the first broker from the list
	first := strings.SplitN(bootstrapServers, ",", 2)[0]
	first = strings.TrimSpace(first)

	if first == "" {
		return fmt.Errorf("no broker address found in bootstrapServers")
	}

	conn, err := dial("tcp", first, timeout)
	if err != nil {
		return fmt.Errorf("cannot reach Kafka broker %s: %w", first, err)
	}
	conn.Close()
	return nil
}
