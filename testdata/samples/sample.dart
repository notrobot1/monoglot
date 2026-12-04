import 'package:db/db.dart';

class User {
  String name;
  bool active;
  User(this.name, this.active);
}

int loadUsers(Db db, int limit) {
  var rows = db.query("SELECT * FROM users", limit);
  var count = 0;
  for (var row in rows) {
    if (row.active && count < limit) {
      count += 1;
      print(row.name);
    } else {
      continue;
    }
  }
  return count;
}
