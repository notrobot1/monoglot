/proc/load_users(db, limit)
	var/list/rows = db.Query("SELECT * FROM users", limit)
	var/count = 0
	for(var/row in rows)
		if(row:active && count < limit)
			count += 1
			world << row:name
		else
			continue
	return count

/mob/player
	var/health = 100
	proc/heal(amount)
		health += amount
