package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/viper"
)

// FindActiveUserByEmail returns nil when the address cannot identify one active account.
func (l LogtoService) FindActiveUserByEmail(email string) (*FetchLogtoUsersResponse, error) {
	users, err := l.FetchUsers(FetchLogtoUsersRequest{
		PageSize: 2,
		SearchParams: map[string]interface{}{
			"search.primaryEmail": email,
			"mode.primaryEmail":   "exact",
		},
	})
	if err != nil {
		return nil, err
	}
	if len(users) != 1 || users[0].Id == "" || users[0].IsSuspended || !strings.EqualFold(users[0].PrimaryEmail, email) {
		return nil, nil
	}
	return &users[0], nil
}

// Assign only the configured human Repair Member role, preserving all other roles.
func (l LogtoService) GrantRepairMember(ctx context.Context, userID string) error {
	id := viper.GetString("logto.repair_member_role_id")
	if id == "" {
		return errors.New("logto.repair_member_role_id is not configured")
	}
	token, err := l.getToken()
	if err != nil {
		return err
	}
	roleURL, err := url.JoinPath(l.BaseURL, "api/roles", id)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, roleURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("role lookup returned %d", res.StatusCode)
	}
	var role LogtoUserRole
	if err := json.NewDecoder(res.Body).Decode(&role); err != nil {
		return err
	}
	if role.Id != id || role.Name != "Repair Member" || role.Type != "User" {
		return errors.New("configured role must be the Repair Member user role")
	}
	body, err := json.Marshal(map[string][]string{"roleIds": {id}})
	if err != nil {
		return err
	}
	assignURL, err := url.JoinPath(l.BaseURL, "api/users", userID, "roles")
	if err != nil {
		return err
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodPost, assignURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("role assignment returned %d", res.StatusCode)
	}
	return nil
}
