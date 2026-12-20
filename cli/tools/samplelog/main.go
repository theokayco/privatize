// Command samplelog writes testdata/samples/pihole.log: one made-up day of a household's Pi-hole log (a phone,
// a tablet, a TV and a laptop) for demos and tests. It is deterministic: the same seed gives the same file.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"sort"
	"time"
)

type device struct {
	ip     string
	hours  [24]float64 // activity by hour
	hosts  map[string]int
	volume int
}

func main() {
	out := flag.String("out", "testdata/samples/pihole.log", "file to write")
	flag.Parse()
	r := rand.New(rand.NewPCG(20261220, 7))
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, time.Local)

	phone := device{ip: "192.168.1.20", volume: 2600, hours: curve(7, 23, []int{8, 12, 13, 18, 21, 22}), hosts: map[string]int{
		"graph.facebook.com": 60, "graph.instagram.com": 45, "edge-mqtt.facebook.com": 25, "scontent.cdninstagram.com": 40,
		"analytics.tiktok.com": 30, "log.byteoversea.com": 28, "mon.byteoversea.com": 18, "ads.tiktok.com": 10,
		"v16m.tiktokcdn.com": 35, "t.appsflyer.com": 22, "launches.appsflyer.com": 8, "inapps.appsflyer.com": 10,
		"app-measurement.com": 40, "firebaselogging-pa.googleapis.com": 25, "googleads.g.doubleclick.net": 30,
		"app.adjust.com": 12, "sdk.iad-01.braze.com": 9, "api.mixpanel.com": 14, "o450123.ingest.sentry.io": 6,
		"api2.branch.io": 7, "aax.amazon-adsystem.com": 6, "api.spotify.com": 30, "spclient.wg.spotify.com": 25,
		"gateway.icloud.com": 30, "time.apple.com": 4, "api.weather.com": 12, "www.nytimes.com": 10, "mail.google.com": 18,
		"i.ytimg.com": 15, "www.youtube.com": 10, "web.whatsapp.com": 12, "g.whatsapp.net": 20, "maps.googleapis.com": 8,
	}}
	tablet := device{ip: "192.168.1.25", volume: 700, hours: curve(16, 21, []int{17, 18, 19}), hosts: map[string]int{
		"unityads.unity3d.com": 20, "applovin.com": 15, "ms.applovin.com": 18, "rt.applovin.com": 12, "ads.mopub.com": 4,
		"app-measurement.com": 15, "googleads.g.doubleclick.net": 12, "t.appsflyer.com": 10, "api.vungle.com": 8,
		"config.unity3d.com": 10, "gateway.icloud.com": 10, "i.ytimg.com": 20, "www.youtube.com": 15, "googlevideo.com": 25,
	}}
	tv := device{ip: "192.168.1.40", volume: 1400, hours: curve(17, 23, []int{19, 20, 21}), hosts: map[string]int{
		"logs.roku.com": 40, "scribe.logs.roku.com": 30, "cooper.logs.roku.com": 20, "ads.roku.com": 15,
		"samsungads.com": 10, "config.samsungads.com": 12, "log-config.samsungacr.com": 18, "samsungacr.com": 14,
		"lcprd1.samsungcloudsolution.net": 10, "aax.amazon-adsystem.com": 14, "device-metrics-us.amazon.com": 12,
		"secure-dcr.imrworldwide.com": 10, "sb.scorecardresearch.com": 8, "www.netflix.com": 15, "api-global.netflix.com": 20,
		"ipv4-c001-lhr001-ix.1.oca.nflxvideo.net": 30, "i.ytimg.com": 10, "www.youtube.com": 12, "time.samsungcloudsolution.com": 6,
	}}
	laptop := device{ip: "192.168.1.31", volume: 1500, hours: curve(8, 23, []int{9, 10, 11, 14, 15, 16, 20}), hosts: map[string]int{
		"www.google-analytics.com": 30, "www.googletagmanager.com": 30, "pagead2.googlesyndication.com": 20,
		"securepubads.g.doubleclick.net": 20, "bat.bing.com": 8, "static.hotjar.com": 6, "ib.adnxs.com": 8,
		"c.amazon-adsystem.com": 8, "ct.pinterest.com": 4, "cdn.segment.com": 6, "api.segment.io": 6, "connect.facebook.net": 12,
		"sb.scorecardresearch.com": 6, "github.com": 30, "en.wikipedia.org": 20, "www.nytimes.com": 15, "cdn.jsdelivr.net": 15,
		"fonts.googleapis.com": 20, "fonts.gstatic.com": 20, "app.slack.com": 30, "zoom.us": 10, "api.stripe.com": 4,
		"www.google.com": 25, "outlook.office365.com": 20, "docs.google.com": 15,
	}}

	type line struct {
		t time.Time
		s string
	}
	var lines []line
	pid := 812
	for _, d := range []device{phone, tablet, tv, laptop} {
		hosts := keys(d.hosts)
		total := 0
		for _, h := range hosts {
			total += d.hosts[h]
		}
		hourSum := 0.0
		for _, v := range d.hours {
			hourSum += v
		}
		for i := 0; i < d.volume; i++ {
			// pick an hour by activity, then a host by weight
			x := r.Float64() * hourSum
			hour := 0
			for ; hour < 23 && x > d.hours[hour]; hour++ {
				x -= d.hours[hour]
			}
			t := day.Add(time.Duration(hour)*time.Hour + time.Duration(r.IntN(3600))*time.Second)
			y := r.IntN(total)
			host := hosts[0]
			for _, h := range hosts {
				if y < d.hosts[h] {
					host = h
					break
				}
				y -= d.hosts[h]
			}
			qtype := "A"
			if r.IntN(3) == 0 {
				qtype = "AAAA"
			} else if r.IntN(12) == 0 {
				qtype = "HTTPS"
			}
			stamp := t.Format("Jan _2 15:04:05")
			lines = append(lines, line{t, fmt.Sprintf("%s dnsmasq[%d]: query[%s] %s from %s", stamp, pid, qtype, host, d.ip)})
			if blocked[host] {
				lines = append(lines, line{t, fmt.Sprintf("%s dnsmasq[%d]: gravity blocked %s is 0.0.0.0", stamp, pid, host)})
			} else if r.IntN(3) == 0 {
				lines = append(lines, line{t, fmt.Sprintf("%s dnsmasq[%d]: cached %s is %s", stamp, pid, host, fakeIP(r))})
			} else {
				lines = append(lines, line{t, fmt.Sprintf("%s dnsmasq[%d]: forwarded %s to 9.9.9.9", stamp, pid, host)})
				lines = append(lines, line{t, fmt.Sprintf("%s dnsmasq[%d]: reply %s is %s", stamp, pid, host, fakeIP(r))})
			}
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].t.Before(lines[j].t) })
	f, err := os.Create(*out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	w := bufio.NewWriter(f)
	for _, l := range lines {
		fmt.Fprintln(w, l.s)
	}
	w.Flush()
	f.Close()
	fmt.Printf("wrote %d lines to %s\n", len(lines), *out)
}

var blocked = map[string]bool{
	"graph.facebook.com": true, "analytics.tiktok.com": true, "log.byteoversea.com": true, "mon.byteoversea.com": true,
	"ads.tiktok.com": true, "t.appsflyer.com": true, "launches.appsflyer.com": true, "inapps.appsflyer.com": true,
	"googleads.g.doubleclick.net": true, "app.adjust.com": true, "aax.amazon-adsystem.com": true, "logs.roku.com": true,
	"scribe.logs.roku.com": true, "ads.roku.com": true, "samsungads.com": true, "config.samsungads.com": true,
	"www.google-analytics.com": true, "pagead2.googlesyndication.com": true, "securepubads.g.doubleclick.net": true,
	"bat.bing.com": true, "ib.adnxs.com": true, "c.amazon-adsystem.com": true, "unityads.unity3d.com": true,
}

func curve(from, to int, peaks []int) [24]float64 {
	var c [24]float64
	for h := 0; h < 24; h++ {
		c[h] = 0.05
		if h >= from && h <= to {
			c[h] = 1
		}
	}
	for _, p := range peaks {
		c[p] += 1.5
	}
	return c
}

func keys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func fakeIP(r *rand.Rand) string {
	return fmt.Sprintf("%d.%d.%d.%d", 23+r.IntN(150), r.IntN(256), r.IntN(256), 1+r.IntN(254))
}
