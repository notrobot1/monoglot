       IDENTIFICATION DIVISION.
       PROGRAM-ID. LOADUSERS.
       DATA DIVISION.
       WORKING-STORAGE SECTION.
       01 WS-COUNT PIC 9(4) VALUE 0.
       01 WS-LIMIT PIC 9(4) VALUE 10.
       01 WS-I     PIC 9(4).
       PROCEDURE DIVISION.
       MAIN-PARA.
           CALL 'DBQUERY' USING WS-LIMIT.
           PERFORM VARYING WS-I FROM 1 BY 1 UNTIL WS-I > WS-LIMIT
               IF WS-COUNT < WS-LIMIT
                   ADD 1 TO WS-COUNT
                   DISPLAY WS-I
               ELSE
                   CONTINUE
               END-IF
           END-PERFORM.
           MOVE WS-COUNT TO RETURN-CODE.
           STOP RUN.
