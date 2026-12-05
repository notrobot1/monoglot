local db = require("db")

function load_users(db, limit)
  local rows = db.query("SELECT * FROM users", limit)
  local count = 0
  for _, row in ipairs(rows) do
    if row.active and count < limit then
      count = count + 1
      print(row.name)
    else
      goto continue
    end
    ::continue::
  end
  return count
end
