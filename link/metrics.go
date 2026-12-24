package link

import (
	"fmt"
	"io"
)

// Named is a link with the label it gets in the metrics.
type Named struct {
	Name string
	*Link
}

// WriteMetrics writes the links' counters in the Prometheus text format,
// which is simple enough that a client library would be overkill: a HELP and a
// TYPE line per metric, then one "name{labels} value" line per time series.
//
// Everything that only goes up is a counter. Prometheus works out rates, and
// so throughput and packet error rate, from how fast they grow.
func WriteMetrics(w io.Writer, links ...Named) {
	metric := func(name, typ, help string, each func(n Named, s Stats)) {
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, typ)
		for _, n := range links {
			each(n, n.Stats())
		}
	}
	metric("goradio_packets_sent_total", "counter", "Packets transmitted.", func(n Named, s Stats) {
		fmt.Fprintf(w, "goradio_packets_sent_total{link=%q} %d\n", n.Name, s.Sent)
	})
	metric("goradio_packets_total", "counter", "Packets by outcome at the receiver.", func(n Named, s Stats) {
		for _, r := range []struct {
			result string
			count  uint64
		}{
			{"ok", s.OK}, {"missed", s.Missed}, {"header_crc", s.HeaderErr}, {"payload_crc", s.PayloadErr}, {"other", s.Other},
		} {
			fmt.Fprintf(w, "goradio_packets_total{link=%q,result=%q} %d\n", n.Name, r.result, r.count)
		}
	})
	metric("goradio_sent_bytes_total", "counter", "Payload bytes transmitted.", func(n Named, s Stats) {
		fmt.Fprintf(w, "goradio_sent_bytes_total{link=%q} %d\n", n.Name, s.SentBytes)
	})
	metric("goradio_received_bytes_total", "counter", "Payload bytes delivered intact.", func(n Named, s Stats) {
		fmt.Fprintf(w, "goradio_received_bytes_total{link=%q} %d\n", n.Name, s.OKBytes)
	})
	metric("goradio_busy_seconds_total", "counter", "Time spent simulating the radio.", func(n Named, s Stats) {
		fmt.Fprintf(w, "goradio_busy_seconds_total{link=%q} %g\n", n.Name, s.Busy.Seconds())
	})
	metric("goradio_ebn0_db", "gauge", "Configured Eb/N0 in dB.", func(n Named, _ Stats) {
		fmt.Fprintf(w, "goradio_ebn0_db{link=%q} %g\n", n.Name, n.Settings().EbN0)
	})
	metric("goradio_modulation_info", "gauge", "Configured payload modulation, as a label.", func(n Named, _ Stats) {
		fmt.Fprintf(w, "goradio_modulation_info{link=%q,scheme=%q} 1\n", n.Name, n.Settings().Scheme)
	})
}
