package main

import (
	"database/sql"
	"fmt"
)

type User struct {
	Name   string
	Active bool
}

func loadUsers(db *sql.DB, limit int) int {
	rows := db.Query("SELECT * FROM users", limit)
	count := 0
	for _, row := range rows {
		if row.Active && count < limit {
			count += 1
			fmt.Println(row.Name)
		} else {
			continue
		}
	}
	return count
}
