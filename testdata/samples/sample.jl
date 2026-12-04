using LibPQ

struct User
    name::String
    active::Bool
end

function load_users(db, limit)
    rows = db.query("SELECT * FROM users", limit)
    count = 0
    for row in rows
        if row.active && count < limit
            count += 1
            println(row.name)
        else
            continue
        end
    end
    return count
end
