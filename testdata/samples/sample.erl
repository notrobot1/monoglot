-module(users).
-export([load_users/2]).

load_users(Db, Limit) ->
    Rows = db:query(Db, "SELECT * FROM users", Limit),
    Count = 0,
    lists:foreach(fun(Row) ->
        case Row#user.active andalso Count < Limit of
            true -> io:format("~s~n", [Row#user.name]);
            false -> ok
        end
    end, Rows),
    Count.
