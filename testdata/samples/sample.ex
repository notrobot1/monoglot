defmodule Users do
  import Ecto.Query

  def load_users(db, limit) do
    rows = Db.query(db, "SELECT * FROM users", limit)
    count = 0
    for row <- rows do
      if row.active and count < limit do
        count = count + 1
        IO.puts(row.name)
      else
        nil
      end
    end
    count
  end
end
