import sqlite3
from os import path

class User:
    def __init__(self, name, active):
        self.name = name
        self.active = active

def load_users(db, limit):
    rows = db.query("SELECT * FROM users", limit)
    count = 0
    for row in rows:
        if row.active and count < limit:
            count += 1
            print(row.name)
        else:
            continue
    return count
