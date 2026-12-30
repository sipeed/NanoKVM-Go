package netbird

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type daemonStatus struct {
	Status        string `json:"status"`
	DaemonVersion string `json:"daemonVersion"`
	FullStatus    struct {
		ManagementState struct {
			Connected bool `json:"connected"`
		} `json:"managementState"`
		LocalPeerState struct {
			IP   string `json:"IP"`
			IPv6 string `json:"ipv6"`
			FQDN string `json:"fqdn"`
		} `json:"localPeerState"`
	} `json:"fullStatus"`
}

type loginResponse struct {
	NeedsSSOLogin           bool   `json:"needsSSOLogin"`
	UserCode                string `json:"userCode"`
	VerificationURI         string `json:"verificationURI"`
	VerificationURIComplete string `json:"verificationURIComplete"`
}

type rpcError struct {
	Code int `json:"code"`
}

func (e *rpcError) Error() string { return "daemonRequestFailed" }

func (s *Service) request(ctx context.Context, method string, input, output any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/daemon.DaemonService/"+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
	if err != nil || len(data) > 2<<20 {
		return errors.New("invalidResponse")
	}
	if resp.StatusCode != http.StatusOK {
		var failure rpcError
		_ = json.Unmarshal(data, &failure)
		return &failure
	}
	if output != nil {
		return json.Unmarshal(data, output)
	}
	return nil
}

// loginOptions builds the daemon Login request. The management server and the
// setup key are the only settings taken from the browser; everything else stays
// server-owned, see peerConfig. This peer only exposes the NanoKVM itself.
func loginOptions(managementURL, setupKey string) map[string]any {
	options := map[string]any{"isUnixDesktopClient": false, "profileName": "default"}
	if managementURL != "" {
		options["managementUrl"] = managementURL
	}
	if setupKey != "" {
		options["setupKey"] = setupKey
	}
	return options
}

// normalizeManagementURL accepts an https origin only, so that a setup key is
// never sent in clear text. An empty value stays empty.
func normalizeManagementURL(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	u, err := url.Parse(value)
	if err != nil || len(value) > 512 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("invalidServer")
	}
	return "https://" + u.Host, nil
}

var setupKeyPattern = regexp.MustCompile(`^[A-Za-z0-9-]{0,128}$`)

func normalizeSetupKey(value string) (string, error) {
	value = strings.TrimSpace(value)
	if !setupKeyPattern.MatchString(value) {
		return "", errors.New("invalidSetupKey")
	}
	return value, nil
}

func peerConfig() map[string]any {
	// v0.80.0 Login only persists the management URL and preshared key.
	// Other preferences must be written using SetConfig before Login/Up.
	// Management and admin URL are deliberately absent: the daemon keeps the
	// stored ones (NetBird Cloud on a new device). Sending defaults here would
	// overwrite a self-hosted server on every start.
	return map[string]any{
		"profileName":        "default",
		"disableAutoConnect": false,
		"disableDns":         true, "disableClientRoutes": true, "disableServerRoutes": true,
		"serverSSHAllowed": false, "remoteJobsAllowed": false,
		"rosenpassEnabled": false, "enableLocalMetrics": false,
	}
}

func authorizationURL(reply loginResponse) (string, error) {
	value := reply.VerificationURIComplete
	if value == "" {
		value = reply.VerificationURI
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return "", errors.New("loginFailed")
	}
	return u.String(), nil
}

func peerAddress(value string) string {
	if prefix, err := netip.ParsePrefix(value); err == nil {
		value = prefix.Addr().String()
	}
	ip, err := netip.ParseAddr(value)
	if err != nil || !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.Zone() != "" {
		return ""
	}
	return ip.String()
}

var hostNamePattern = regexp.MustCompile(`(?i)^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// peerName returns the FQDN if it can be used as the host of a URL.
func peerName(value string) string {
	value = strings.TrimSuffix(value, ".")
	if len(value) > 253 || !hostNamePattern.MatchString(value) {
		return ""
	}
	return value
}

func accessURL(scheme string, port int, address string) string {
	host := address
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if scheme == "https" && port != 443 || scheme == "http" && port != 80 {
		host = net.JoinHostPort(address, strconv.Itoa(port))
	}
	return (&url.URL{Scheme: scheme, Host: host}).String()
}

func readSmallFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4097))
	if len(data) > 4096 {
		return "", errors.New("invalidFile")
	}
	return string(data), err
}
