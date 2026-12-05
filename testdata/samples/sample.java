package org.example;

import java.util.List;

public class Repo {
    private int total;

    public int loadUsers(Db db, int limit) {
        var rows = db.query("SELECT * FROM users", limit);
        int count = 0;
        for (User row : rows) {
            if (row.active && count < limit) {
                count += 1;
                System.out.println(row.name);
            } else {
                continue;
            }
        }
        return count;
    }
}
