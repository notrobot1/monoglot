require "db"

class User
  attr_reader :name, :active
end

def load_users(db, limit)
  rows = db.query("SELECT * FROM users", limit)
  count = 0
  for row in rows
    if row.active && count < limit
      count += 1
      puts(row.name)
    else
      next
    end
  end
  return count
end
