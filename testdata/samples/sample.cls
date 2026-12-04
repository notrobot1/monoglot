public class UserRepo {
    public Integer loadUsers(Db db, Integer limit) {
        List<User> rows = db.query('SELECT * FROM users', limit);
        Integer count = 0;
        for (User row : rows) {
            if (row.active && count < limit) {
                count += 1;
                System.debug(row.name);
            } else {
                continue;
            }
        }
        return count;
    }
}
