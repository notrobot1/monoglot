Imports System.Data

Public Class Repo
    Public Function LoadUsers(db As Db, limit As Integer) As Integer
        Dim rows = db.Query("SELECT * FROM users", limit)
        Dim count As Integer = 0
        For Each row In rows
            If row.Active AndAlso count < limit Then
                count += 1
                Console.WriteLine(row.Name)
            Else
                Continue For
            End If
        Next
        Return count
    End Function
End Class
