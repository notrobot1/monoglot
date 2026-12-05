import { Db } from "./db";

interface User {
  name: string;
  active: boolean;
}

export function loadUsers(db: Db, limit: number): number {
  const rows = db.query("SELECT * FROM users", limit);
  let count: number = 0;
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
