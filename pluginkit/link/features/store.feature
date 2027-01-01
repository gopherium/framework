Feature: Keeping the compiled packages of a program in a store
  A store is made once for each version of a program, on a build machine,
  from the released program and the source it was built from. It holds the
  compiled packages of the program, the ones a plugin may import beside
  them, and Go's compiler and linker. It gives back the released program
  byte for byte, so a program built in a way a store cannot repeat is
  rejected.

  Scenario: A store says which program it was made from
    Given the program "greeter" 1.4.0 and its source
    When its store is made
    Then the store names the version 1.4.0, the commit and the platform of the program

  Scenario: Making a store twice gives the same store
    Given the program "greeter" 1.4.0 and its source
    When its store is made twice
    Then both have the same checksum

  Scenario: A store leaves out the packages of Go that are not for plugins
    Given the program "greeter" 1.4.0 and its source
    And a plugin may import "testing" and all packages below it
    When its store is made
    Then the store holds "testing/iotest"
    And the store holds "internal/sysinfo", which "testing" imports
    And the store does not hold "testing/internal/testdeps"

  Scenario: A program built with settings a store cannot repeat is rejected
    Given the program "greeter" built with debug information
    When its store is made
    Then it is rejected, and the error names "-gcflags"

  Scenario: A store that does not give back its program is not kept
    Given the program "greeter" built with a variable that is not listed for its store
    When its store is made
    Then it is rejected, and the error names the program
    And there is no store

  Scenario: A source that asks for other libraries than the program holds is rejected
    Given the program "greeter" built with version 0.2.0 of the library "words"
    And its source asks for version 0.3.0 of "words" since then
    When its store is made
    Then it is rejected, and the error names "words" and both versions
