*** Settings ***
Library    DatabaseLibrary

*** Variables ***
${LIMIT}    10

*** Test Cases ***
Load Users Test
    ${count}=    Load Users    ${DB}    ${LIMIT}
    Should Be True    ${count} < ${LIMIT}

*** Keywords ***
Load Users
    [Arguments]    ${db}    ${limit}
    ${rows}=    Query    SELECT * FROM users
    ${count}=    Set Variable    0
    FOR    ${row}    IN    @{rows}
        IF    ${count} < ${limit}
            ${count}=    Evaluate    ${count} + 1
            Log    ${row}
        ELSE
            Continue For Loop
        END
    END
    RETURN    ${count}
