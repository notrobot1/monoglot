open Db

type user = { name : string; active : bool }

let load_users db limit =
  let rows = Db.query db "SELECT * FROM users" limit in
  let count = ref 0 in
  List.iter (fun row ->
    if row.active && !count < limit then begin
      count := !count + 1;
      print_endline row.name
    end else
      ()
  ) rows;
  !count
