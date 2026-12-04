<?php
function loadUsers($db, $limit) {
    $rows = $db->query("SELECT * FROM users", $limit);
    $count = 0;
    foreach ($rows as $row) {
        if ($row->active && $count < $limit) {
            $count += 1;
            echo $row->name;
        } else {
            continue;
        }
    }
    return $count;
}
