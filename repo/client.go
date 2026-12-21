package repo

import (
	"database/sql"
	"time"

	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/util"

	"github.com/Masterminds/squirrel"
)

func GetClientByOpenId(openId string) (model.Client, error) {
	statement, args, _ := sq.Select("*").From("client").Where(squirrel.Eq{"openid": openId}).ToSql()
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
	statement, args, _ := sq.Select("*").From("client").Where(squirrel.Eq{"logto_id": logtoId}).ToSql()
	client := model.Client{}
	if err := db.Get(&client, statement, args...); err != nil {
		if err == sql.ErrNoRows {
			return model.Client{}, nil
		}
		return model.Client{}, err
	}
	return client, nil
}

func GetClientById(clientId int64) (model.Client, error) {
	statement, args, _ := sq.Select("*").From("client").Where(squirrel.Eq{"client_id": clientId}).ToSql()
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
        RETURNING client_id`, client.OpenId, client.LogtoId, time.Now()).Scan(&client.ClientId)
	if err != nil {
		return err
	}
	return nil
}

// FindAccountLinks only resolves existing profiles. A role never grants ownership.
func FindAccountLinks(subject string) (string, int64, error) {
	var member sql.NullString
	var client sql.NullInt64
	err := db.QueryRow(`SELECT CASE WHEN p.deleted_at IS NULL AND r.role IN ('member','admin') THEN p.student_id END, c.client_id
		FROM users u
		LEFT JOIN client_profile c ON c.user_id = u.id
		LEFT JOIN member_profile p ON p.user_id = u.id
		LEFT JOIN user_role ur ON ur.user_id = u.id
		LEFT JOIN role r ON r.role_id = ur.role_id
		WHERE u.logto_id = $1`, subject).Scan(&member, &client)
	if err == sql.ErrNoRows {
		return "", 0, nil
	}
	return member.String, client.Int64, err
}
