const std = @import("std");

const User = struct {
    name: []const u8,
    active: bool,
};

fn loadUsers(db: *Db, limit: i32) i32 {
    const rows = db.query("SELECT * FROM users", limit);
    var count: i32 = 0;
    for (rows) |row| {
        if (row.active and count < limit) {
            count += 1;
            std.debug.print("{s}\n", .{row.name});
        } else {
            continue;
        }
    }
    return count;
}
