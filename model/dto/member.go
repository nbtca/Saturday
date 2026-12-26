package dto

import model "github.com/nbtca/saturday/model"

type CreateMemberRequest struct {
	UserID    string `json:"userId" format:"uuid"`
	StudentID string `json:"studentId" pattern:"^[0-9]{10}$"`
	Name      string `json:"name" minLength:"1" maxLength:"20"`
	Section   string `json:"section" minLength:"1" maxLength:"20"`
	Role      string `json:"role" enum:"member,admin"`
}

type CreateMemberTokenResponse struct {
	model.Member
	Token string `json:"token"`
}

type UpdateMemberBasicRequest struct {
	Name     string `json:"name,omitempty" maxLength:"20"`
	Section  string `json:"section,omitempty" maxLength:"20"`
	Role     string `json:"role,omitempty" enum:"member,admin,member_inactive,admin_inactive"`
	JoinYear *int   `json:"joinYear,omitempty" minimum:"1900" maximum:"9999"`
}

type UpdateMemberRequest struct {
	Visibility string  `json:"visibility,omitempty" enum:"public,members,private"`
	Phone      *string `json:"phone,omitempty" maxLength:"11"`
	QQ         *string `json:"qq,omitempty" maxLength:"20"`
}

type ActivateMemberRequest struct {
	Alias string `json:"alias,omitempty" maxLength:"20"`
	Bio   string `json:"bio,omitempty" maxLength:"1000"`
	Phone string `json:"phone,omitempty" maxLength:"11"`
	QQ    string `json:"qq,omitempty" maxLength:"20"`
}

type UpdateAvatarRequest struct {
	Url string `json:"url" binding:"required"`
}
