(defpackage :users (:use :cl))

(defun load-users (db limit)
  (let ((rows (db-query db "SELECT * FROM users" limit))
        (count 0))
    (dolist (row rows)
      (if (and (user-active row) (< count limit))
          (progn
            (incf count 1)
            (print (user-name row)))
          nil))
    count))
