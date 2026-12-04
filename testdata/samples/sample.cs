using System;

public class User {
    public string Name;
    public bool Active;
}

public class Repo {
    public int LoadUsers(Db db, int limit) {
        var rows = db.Query("SELECT * FROM users", limit);
        int count = 0;
        foreach (var row in rows) {
            if (row.Active && count < limit) {
                count += 1;
                Console.WriteLine(row.Name);
            } else {
                continue;
            }
        }
        return count;
    }
}
