unit Users;

interface

uses SysUtils, Db;

implementation

function LoadUsers(db: TDb; limit: Integer): Integer;
var
  rows: TRows;
  row: TRow;
  count: Integer;
begin
  rows := db.Query('SELECT * FROM users', limit);
  count := 0;
  for row in rows do
  begin
    if row.Active and (count < limit) then
    begin
      count := count + 1;
      WriteLn(row.Name);
    end
    else
      Continue;
  end;
  Result := count;
end;

end.
