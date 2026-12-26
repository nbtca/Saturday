package model

type Client struct {
	UserID      string `json:"userId" db:"user_id"`
	OpenId      string `json:"-"`
	LogtoId     string `json:"-" db:"logto_id"`
	GmtCreate   string `json:"gmtCreate" db:"gmt_create"`
	GmtModified string `json:"gmtModified" db:"gmt_modified"`
}
