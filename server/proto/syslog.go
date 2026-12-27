package proto

type GetSyslogRsp struct {
	Enabled   bool   `json:"enabled"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Protocol  string `json:"protocol"`
	Connected bool   `json:"connected"`
	Sent      uint64 `json:"sent"`
	Dropped   uint64 `json:"dropped"`
	LastError string `json:"lastError"`
}

type SetSyslogReq struct {
	Enabled  *bool  `json:"enabled" form:"enabled" validate:"required"`
	Host     string `json:"host" form:"host"`
	Port     int    `json:"port" form:"port" validate:"required,min=1,max=65535"`
	Protocol string `json:"protocol" form:"protocol" validate:"required,oneof=udp tcp tls"`
}
