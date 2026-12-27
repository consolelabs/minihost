package found

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
)

// gateway is the way out, and what it says about itself. Its serial number is not read.
type gateway struct {
	ip    string
	known bool
	Type  string `xml:"device>deviceType"`
	Name  string `xml:"device>friendlyName"`
	Maker string `xml:"device>manufacturer"`
	Model string `xml:"device>modelName"`
}

const gatewayType = "urn:schemas-upnp-org:device:InternetGatewayDevice:"

var (
	errAsk   = errors.New("the question could not be sent")
	location = regexp.MustCompile(`(?im)^location:\s*(http://\S+)`)
)

func (s *scan) router(ssdp string) gateway {
	out, why := s.run(tableTime, "/sbin/route", "-n", "get", "default")
	if why != "" {
		s.gap("the router", why+", or this Mac is on no network", "")
		return gateway{}
	}
	_, rest, _ := strings.Cut(out, "gateway: ")
	word, _, _ := strings.Cut(rest, "\n")
	ip, _ := netip.ParseAddr(word)
	if !ip.Is4() {
		s.gap("the router", "the way out of this Mac names no router, for example with a VPN", "")
		return gateway{}
	}
	ctx, cancel := context.WithTimeout(s.ctx, askTime)
	defer cancel()
	g, err := ask(ctx, ssdp, ip)
	if g.ip = ip.String(); errors.Is(err, errAsk) {
		s.gap("the name of the router", "this Mac could not ask on the local network", localNetwork)
	} else if err != nil {
		s.gap("the name of the router", "it did not say its name", "the account of the router")
	}
	return g
}

// ask sends one question to the local network and reads one page, only from the router.
func ask(ctx context.Context, to string, router netip.Addr) (d gateway, err error) {
	if !router.IsPrivate() && !router.IsLoopback() {
		return d, errors.New("not an address of a home")
	}
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return d, errAsk
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.SetDeadline(time.Unix(1, 0)) })()
	q := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: " + gatewayType + "1\r\n\r\n"
	if _, err := conn.WriteToUDPAddrPort([]byte(q), netip.MustParseAddrPort(to)); err != nil {
		return d, errAsk
	}
	for buf := make([]byte, 8<<10); ; {
		n, from, err := conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			return d, err
		}
		if m := location.FindSubmatch(buf[:n]); m != nil && from.Addr().Unmap() == router {
			if u, err := url.Parse(string(m[1])); err == nil && u.Hostname() == router.String() {
				return describe(ctx, u.String())
			}
		}
	}
}

func describe(ctx context.Context, page string) (d gateway, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, page, nil)
	if err != nil {
		return d, err
	}
	res, err := (&http.Transport{DisableKeepAlives: true, DialContext: gate.Dialer(config.InUse()).DialContext}).RoundTrip(req) // no proxy, follows nothing
	if err != nil {
		return d, err
	}
	defer res.Body.Close()
	err = xml.NewDecoder(io.LimitReader(res.Body, 256<<10)).Decode(&d)
	if err != nil || res.StatusCode != http.StatusOK || !strings.HasPrefix(d.Type, gatewayType) {
		return gateway{}, errors.New("no description of a router")
	}
	return gateway{known: true, Name: clean(d.Name), Maker: clean(d.Maker), Model: clean(d.Model)}, nil
}
