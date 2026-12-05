package org.example

import java.util.List

data class User(val name: String, val active: Boolean)

fun loadUsers(db: Db, limit: Int): Int {
    val rows = db.query("SELECT * FROM users", limit)
    var count = 0
    for (row in rows) {
        if (row.active && count < limit) {
            count += 1
            println(row.name)
        } else {
            continue
        }
    }
    return count
}
