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
}
