module users
  use dbmod
contains
  integer function load_users(db, limit)
    integer, intent(in) :: limit
    integer :: count, i
    integer :: rows(10)
    rows = db_query("SELECT * FROM users", limit)
    count = 0
    do i = 1, size(rows)
      if (rows(i) > 0 .and. count < limit) then
        count = count + 1
        print *, rows(i)
      else
        cycle
      end if
    end do
    load_users = count
  end function load_users
end module users
