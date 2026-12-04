CREATE TABLE users (id INT PRIMARY KEY, name TEXT, active BOOLEAN);
SELECT name, id FROM users WHERE active = TRUE AND id < 10 ORDER BY name;
INSERT INTO users (id, name) VALUES (1, 'bob');
UPDATE users SET active = FALSE WHERE id = 2;
DELETE FROM users WHERE id > 100;
