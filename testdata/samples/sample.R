library(DBI)

load_users <- function(db, limit) {
  rows <- db$query("SELECT * FROM users", limit)
  count <- 0
  for (row in rows) {
    if (row$active && count < limit) {
      count <- count + 1
      print(row$name)
    } else {
      next
    }
  }
  return(count)
}
