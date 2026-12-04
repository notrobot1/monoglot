use std::collections::HashMap;

struct User {
    name: String,
    active: bool,
}

fn load_users(db: &Db, limit: i32) -> i32 {
    let rows = db.query("SELECT * FROM users", limit);
    let mut count = 0;
    for row in rows {
        if row.active && count < limit {
            count += 1;
            println!("{}", row.name);
        } else {
            continue;
        }
    }
    return count;
}
