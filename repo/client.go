package repo

import (
	"database/sql"
	"time"

	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/util"

	"github.com/Masterminds/squirrel"
)

func clientStatement() squirrel.SelectBuilder {
	return sq.Select("c.user_id", "c.openid", "c.gmt_create", "c.gmt_modified", "coalesce(u.logto_id,'') AS logto_id").
		From("client_profile c").Join("users u ON u.id=c.user_id")
}

func GetClientByOpenId(openId string) (model.Client, error) {
	statement, args, _ := clientStatement().Where(squirrel.Eq{"openid": openId}).ToSql()
	client := model.Client{}
	if err := db.Get(&client, statement, args...); err != nil {
		if err == sql.ErrNoRows {
			return model.Client{}, nil
		}
		return model.Client{}, err
	}
	return client, nil
}

func GetClientByLogtoId(logtoId string) (model.Client, error) {
	statement, args, _ := clientStatement().Where(squirrel.Eq{"logto_id": logtoId}).ToSql()
	client := model.Client{}
	if err := db.Get(&client, statement, args...); err != nil {
		if err == sql.ErrNoRows {
			return model.Client{}, nil
		}
		return model.Client{}, err
	}
	return client, nil
}

func GetClientByUserID(clientUserID string) (model.Client, error) {
	statement, args, _ := clientStatement().Where(squirrel.Eq{"c.user_id": clientUserID}).ToSql()
	client := model.Client{}
	if err := db.Get(&client, statement, args...); err != nil {
		if err == sql.ErrNoRows {
			return model.Client{}, nil
		}
		return model.Client{}, err
	}
	return client, nil
}

func CreateClient(client *model.Client) error {
	client.GmtCreate = util.GetDate()
	client.GmtModified = util.GetDate()
	err := db.QueryRow(`INSERT INTO client_profile (openid, user_id, gmt_create, gmt_modified)
        VALUES ($1, account_for($2), $3, $3)
        ON CONFLICT (user_id) DO UPDATE SET user_id = excluded.user_id
        RETURNING user_id`, client.OpenId, client.LogtoId, time.Now()).Scan(&client.UserID)
	if err != nil {
		return err
	}
	return nil
}

// FindAccountLinks only resolves existing profiles. A role never grants ownership.
func FindAccountLinks(subject string) (string, string, error) {
	var member sql.NullString
	var client sql.NullString
	err := db.QueryRow(`SELECT CASE WHEN p.deleted_at IS NULL AND r.role IN ('member','admin') THEN p.user_id END, c.user_id
		FROM users u
		LEFT JOIN client_profile c ON c.user_id = u.id
		LEFT JOIN member_profile p ON p.user_id = u.id
		LEFT JOIN user_role ur ON ur.user_id = u.id
		LEFT JOIN role r ON r.role_id = ur.role_id
		WHERE u.logto_id = $1`, subject).Scan(&member, &client)
	if err == sql.ErrNoRows {
		return "", "", nil
	}
	return member.String, client.String, err
}
