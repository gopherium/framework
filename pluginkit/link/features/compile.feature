Feature: Compiling a plugin against a store
  A plugin is compiled once for each version of a program, on a build
  machine, against the store of that version. It brings its own packages
  and the libraries only it uses. The rest comes from the store.

  Background:
    Given the store of the program "greeter" 1.4.0

  Scenario: A plugin with a second package, an embedded file and a library of its own
    Given the module of the plugin "poems", with all three
    When it is compiled against the store
    Then the compiled plugin holds its two packages and the library
    And a program linked with it greets with the text of the embedded file

  Scenario: Compiling a plugin twice gives the same files
    Given the module of the plugin "poems"
    When it is compiled against the store twice
    Then both have the same checksum

  Scenario: A plugin gets the program's version of a library they share
    Given a plugin that asks for an older version of a library the program uses
    When it is compiled against the store
    Then a program linked with it uses the program's version

  Scenario: A plugin made for an older SDK works with the program's SDK
    Given a plugin that asks for an older version of the SDK
    When it is compiled against the store
    Then a program linked with it greets with the text of the plugin

  Scenario: A plugin brings a package of a shared library that the program does not use
    Given a plugin that uses such a package
    When it is compiled against the store
    Then a program linked with it greets with the text of that package

  Scenario: A plugin that needs a newer version of a shared library is rejected
    Given a plugin that asks for a newer version of a library the program uses
    When it is compiled against the store
    Then it is rejected, and the error names the library and both versions

  Scenario: A plugin that needs a newer version of an indirect library of the program is rejected
    Given a plugin that asks for a newer version of a library that only a library of the program uses
    When it is compiled against the store
    Then it is rejected, and the error names the library and both versions

  Scenario: A plugin whose own library needs a newer version of a shared library is rejected
    Given a plugin with a library that asks for a newer version of a library the program uses
    When it is compiled against the store
    Then it is rejected, and the error names the library and both versions

  Scenario: A plugin gets the newer version of a library that another plugin brings
    Given the plugin "songs", which uses version 0.3.0 of the library "verses"
    And the module of the plugin "poems", which asks for version 0.2.0 of it
    When it is compiled against the store with the library versions of "songs"
    Then a program linked with both greets with version 0.3.0 of the library

  Scenario: A plugin that needs a newer version of a library than another plugin brings is rejected
    Given the plugin "poems", which uses version 0.2.0 of the library "verses"
    And the module of the plugin "songs", which asks for version 0.3.0 of it
    When it is compiled against the store with the library versions of "poems"
    Then it is rejected, and the error names the library and both versions

  Scenario: A plugin that imports a library it does not require is rejected
    Given a plugin that imports a library no go.mod requires
    When it is compiled against the store
    Then it is rejected, and the error names the library

  Scenario: A plugin that needs a library of the machine is rejected
    Given a plugin that needs "libexample.so.1" on the machine the program runs on
    When it is compiled against the store
    Then it is rejected, and the error names "libexample.so.1"

  Scenario: A plugin that imports an internal package of the program is rejected
    Given a plugin that imports an internal package of the program
    When it is compiled against the store
    Then it is rejected, and the error names the package

  Scenario: A plugin that imports a package of the program outside its SDK is rejected
    Given a plugin that imports the package of the built-in plugin "welcome"
    When it is compiled against the store
    Then it is rejected, and the error names the package

  Scenario: A plugin that takes a private variable of the program by a linkname line is rejected
    Given a plugin with a linkname line for a private variable of the program
    When it is compiled against the store
    Then it is rejected, and the error names the package, the variable, the file and the line

  Scenario: A plugin with assembly is rejected
    Given a plugin with an assembly file
    When it is compiled against the store
    Then it is rejected, and the error names the package

  Scenario: A plugin that does not compile is rejected with the compiler's message
    Given a plugin that calls a function the SDK does not have
    When it is compiled against the store
    Then it is rejected, and the error names the file, the line and the function

  Scenario: A plugin with code for the browser is rejected
    Given a plugin whose manifest names a frontend
    When it is compiled against the store
    Then it is rejected, and the error names "frontend"

  Scenario: A plugin that registers nothing is rejected
    Given a plugin without the function "Register"
    When it is compiled against the store
    Then it is rejected, and the error names the function

  Scenario: A plugin with the id of a built-in plugin is rejected
    Given a plugin with the id of the built-in plugin "welcome"
    When it is compiled against the store
    Then it is rejected, and the error names "welcome"

  Scenario: A plugin whose manifest names another version is rejected
    Given version 0.2.0 of a plugin whose manifest says 0.1.0
    When it is compiled against the store
    Then it is rejected, and the error names both versions
