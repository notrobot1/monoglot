# Users

Some text about loading users.

```python
def load_users(db, limit):
    return db.query(limit)
```

## Go version

```go
func loadUsers(db *DB) int { return db.Count() }
```
