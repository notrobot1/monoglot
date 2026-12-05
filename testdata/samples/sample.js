import { Db } from "./db.js";

class User {
  constructor(name, active) {
    this.name = name;
    this.active = active;
  }
}

function loadUsers(db, limit) {
  const rows = db.query("SELECT * FROM users", limit);
  let count = 0;
  for (const row of rows) {
    if (row.active && count < limit) {
      count += 1;
      console.log(row.name);
    } else {
      continue;
    }
  }
  return count;
}

const double = (x) => x * 2;
