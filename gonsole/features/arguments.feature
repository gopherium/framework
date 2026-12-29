Feature: Arguments a command line can leave out
  A command names its arguments in order. The first ones are required. A
  command line can leave out the ones after them, so one command can work
  on the one thing the line names, or on all of them when it names none.
  The program here is myapp.

  Background:
    Given a program whose command "report:send" takes the argument "month" and the optional argument "format"

  Scenario: A command line gives every argument
    When the operator runs "report:send may pdf"
    Then the command exits with code 0
    And the output is "report:send may pdf"

  Scenario: A command line leaves out the optional argument
    When the operator runs "report:send may"
    Then the command exits with code 0
    And the output is "report:send may"

  Scenario: A command line that leaves out a required argument is rejected
    When the operator runs "report:send"
    Then the command exits with code 2
    And the error output holds the line "myapp: report:send wants <month>"
    And the output is empty

  Scenario: A command line with more arguments than the command takes is rejected
    When the operator runs "report:send may pdf maria.perez@example.com"
    Then the command exits with code 2
    And the error output holds the line "myapp: report:send takes at most 2 arguments, got 3"
    And the output is empty

  Scenario: The help page shows which argument a command line can leave out
    When the operator runs "report:send -h"
    Then the command exits with code 0
    And the output holds "myapp report:send <month> [<format>]"
