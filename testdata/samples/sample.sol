pragma solidity ^0.8.0;
import "./Db.sol";

contract Users {
    uint count;

    function loadUsers(Db db, uint limit) public returns (uint) {
        uint[] memory rows = db.query("SELECT * FROM users", limit);
        uint count = 0;
        for (uint i = 0; i < rows.length; i++) {
            if (rows[i] > 0 && count < limit) {
                count += 1;
                emit Log(rows[i]);
            } else {
                continue;
            }
        }
        return count;
    }
}
