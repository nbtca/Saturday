package repo

import (
	_ "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
)

func ExistRole(role string) (bool, error) {
	var count int
	err := db.Get(&count, db.Rebind("SELECT count(*) as count FROM role where role = ?"), role)
	if err != nil {
		return false, err
	}
	if count == 0 {
		return false, nil
	}
	return true, nil
}

func SetMemberRole(memberId string, role string, conn *sqlx.Tx) error {
	_, err := conn.Exec(`INSERT INTO user_role (user_id, role_id)
		VALUES ((SELECT user_id FROM member_profile WHERE student_id=$1),
		        (SELECT role_id FROM role WHERE role=$2))
		ON CONFLICT (user_id) DO UPDATE SET role_id=excluded.role_id`, memberId, role)
	return err
}
