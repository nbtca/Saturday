package model

type User struct {
	UserID string `json:"userId" db:"id" format:"uuid"`
	Alias  string `json:"alias"`
	Avatar string `json:"avatar"`
	Bio    string `json:"bio"`
}

type UserChanges struct {
	Alias  *string `json:"alias,omitempty" maxLength:"50"`
	Avatar *string `json:"avatar,omitempty" maxLength:"255"`
	Bio    *string `json:"bio,omitempty" maxLength:"1000"`
}
