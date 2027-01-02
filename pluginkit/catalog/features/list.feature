Feature: Reading the signed list of a repository
  A repository is two kinds of files on a web server. The list names every
  plugin and where to download it, and is signed with the list key. The
  timestamp file is small, is signed again every day with the timestamp
  key, and names the newest list. A program reads both and uses nothing
  of a list it cannot trust: one that somebody else signed, one that was
  changed, an old one that is given out again, or one without an end.

  Scenario: The newest list is read
    Given a repository whose newest list is 20 and names the plugin "events"
    When a program that last read the list 10 reads the newest list
    Then it has the list 20 with the plugin "events"

  Scenario: The list is read again while there is no newer one
    Given a repository whose newest list is 20 and names the plugin "events"
    When a program that last read the list 20 reads the newest list
    Then it has the list 20 with the plugin "events"

  Scenario: An older program reads a list with a newer field
    Given a repository whose newest list is 20 and names the plugin "events"
    And the plugin has a field the program does not know
    When a program that last read the list 10 reads the newest list
    Then it has the list 20 with the plugin "events"

  Scenario: The program tells the repository nothing about itself
    Given a repository whose newest list is 20 and names the plugin "events"
    When a program that last read the list 10 reads the newest list
    Then the repository was asked only for the timestamp file and the list 20
    And each request has only the headers "Accept-Encoding" and "User-Agent"

  Scenario: A list that somebody else signed is rejected
    Given a repository whose newest list is 20 and names the plugin "events"
    And somebody else signed the list
    When a program that last read the list 10 reads the newest list
    Then it is rejected, and the error names the list 20 and "signature"

  Scenario: The timestamp key cannot sign a list
    Given a repository whose newest list is 20 and names the plugin "events"
    And the timestamp key signed the list
    When a program that last read the list 10 reads the newest list
    Then it is rejected, and the error names the list 20 and "signature"

  Scenario: A timestamp file that somebody else signed is rejected
    Given a repository whose newest list is 20 and names the plugin "events"
    And somebody else signed the timestamp file
    When a program that last read the list 10 reads the newest list
    Then it is rejected, and the error names the timestamp file and "signature"

  Scenario: An older list that is given out again is rejected
    Given a repository whose newest list is 20 and names the plugin "events"
    When a program that last read the list 30 reads the newest list
    Then it is rejected, and the error names the timestamp file, "20" and "30"

  Scenario: A repository that stopped signing is rejected after some days
    Given a repository whose newest list is 20 and names the plugin "events"
    And its timestamp file is valid until 2027-01-08
    When a program reads the newest list on 2027-01-08
    Then it is rejected, and the error names the timestamp file and "2027-01-08"

  Scenario: A list that is not valid any more is rejected
    Given a repository whose newest list is 20 and names the plugin "events"
    And its list is valid until 2027-01-05
    When a program reads the newest list on 2027-01-06
    Then it is rejected, and the error names the list 20 and "2027-01-05"

  Scenario: A list that was changed is rejected
    Given a repository whose newest list is 20 and names the plugin "events"
    And one letter of the list was changed
    When a program that last read the list 10 reads the newest list
    Then it is rejected, and the error names the list 20 and "SHA-256"

  Scenario: A list without an end is not read to the end
    Given a repository whose newest list is 20 and names the plugin "events"
    And the web server never stops sending the list
    When a program that last read the list 10 reads the newest list
    Then it is rejected, and the error names the list 20 and "bytes"

  Scenario: A list larger than the program accepts is not asked for
    Given a repository whose newest list is 20 and names the plugin "events"
    And the program accepts a list of 100 bytes
    When a program that last read the list 10 reads the newest list
    Then it is rejected, and the error names the timestamp file and "100"
    And the repository was asked only for the timestamp file

  Scenario: A repository that moved on to a newer format is rejected
    Given a repository whose newest list is 20 and names the plugin "events"
    And its timestamp file has the format 2
    When a program that last read the list 10 reads the newest list
    Then it is rejected, and the error names the timestamp file and "format 2"
