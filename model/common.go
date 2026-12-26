package model

type Identity struct {
	Id           string
	ClientUserID string
	Member       Member
	Role         string
}
