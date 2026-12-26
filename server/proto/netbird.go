package proto

type NetBirdLoginReq struct {
	// Empty keeps the management server the daemon already has.
	ManagementURL string `json:"managementUrl" form:"managementUrl"`
	// Empty starts the SSO login. The key is passed to the daemon, not stored.
	SetupKey  string `json:"setupKey" form:"setupKey"`
	Challenge string `json:"challenge" form:"challenge"`
}

type NetBirdStatusRsp struct {
	State     string `json:"state"`
	Busy      bool   `json:"busy"`
	Enabled   bool   `json:"enabled"`
	Running   bool   `json:"running"`
	Version   string `json:"version"`
	Name      string `json:"name"`
	IP        string `json:"ip"`
	AccessURL string `json:"accessUrl"`
	AuthURL   string `json:"authUrl"`
	UserCode  string `json:"userCode"`
	Error     string `json:"error"`
	// ManagementURL is only reported while a login is possible.
	ManagementURL string `json:"managementUrl"`
	IPv6          string `json:"ipv6"`
	// NameURL and IPv6URL are the access addresses by FQDN and IPv6; AccessURL
	// stays the IPv4 one.
	NameURL string `json:"nameUrl"`
	IPv6URL string `json:"ipv6Url"`
}
