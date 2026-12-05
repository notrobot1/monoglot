package org.example

import scala.collection.mutable

case class User(name: String, active: Boolean)

object Repo {
  def loadUsers(db: Db, limit: Int): Int = {
    val rows = db.query("SELECT * FROM users", limit)
    var count = 0
    for (row <- rows) {
      if (row.active && count < limit) {
        count += 1
        println(row.name)
      }
    }
    count
  }
}
