Import-Module DbTools

function Load-Users($db, $limit) {
    $rows = $db.Query("SELECT * FROM users", $limit)
    $count = 0
    foreach ($row in $rows) {
        if ($row.Active -and $count -lt $limit) {
            $count += 1
            Write-Host $row.Name
        } else {
            continue
        }
    }
    return $count
}
