import Foundation

struct User {
    let name: String
    let active: Bool
}

func loadUsers(db: Db, limit: Int) -> Int {
    let rows = db.query("SELECT * FROM users", limit)
    var count = 0
    for row in rows {
        if row.active && count < limit {
            count += 1
            print(row.name)
        } else {
            continue
        }
    }
    return count
}
