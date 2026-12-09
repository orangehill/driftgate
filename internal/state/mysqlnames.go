package state

import "strings"

// A table name the server reports does not always spell the table as
// information_schema.TABLES does. With lower_case_table_names=2 (the macOS
// default) a table keeps the case it was created with, but CHECKSUM TABLE,
// performance_schema (MySQL) and TABLE_STATISTICS (MariaDB) name it in lower
// case, and a foreign key names the table it references as its statement
// wrote it. With 1 (Windows) every name is in lower case; with 0 (Linux)
// names are compared exactly and nothing here changes them.

// tableNames gives a name the server reports back as the table is spelled
// in information_schema.TABLES (see newTableNames).
type tableNames struct {
	fold   bool              // the server compares table names without case
	tables map[string]string // lower case → table; "" when two tables share it
}

// newTableNames reads names against tables. fold is whether the server
// compares table names without case (lower_case_table_names is not 0);
// without it every name stays as it is. Such a server holds no two tables
// whose names differ only in case; should tables still have them, a name
// that matches both stays as reported, never given to either.
func newTableNames(fold bool, tables []string) tableNames {
	n := tableNames{fold: fold}
	if !fold {
		return n
	}
	n.tables = make(map[string]string, len(tables))
	for _, t := range tables {
		k := strings.ToLower(t)
		if _, ok := n.tables[k]; ok && n.tables[k] != t {
			n.tables[k] = "" // two tables differ only in case: keep the name as reported
			continue
		}
		n.tables[k] = t
	}
	return n
}

// of is the table name reports: the table it names, spelled as in tables,
// or name itself when no single table matches it.
func (n tableNames) of(name string) string {
	if !n.fold {
		return name
	}
	if t := n.tables[strings.ToLower(name)]; t != "" {
		return t
	}
	return name
}

// same reports whether two database names name the same database.
func (n tableNames) same(a, b string) bool {
	if n.fold {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// trim is the table of a db.table name (CHECKSUM TABLE's), as reported.
func (n tableNames) trim(name, db string) string {
	if len(name) > len(db) && name[len(db)] == '.' && n.same(name[:len(db)], db) {
		return name[len(db)+1:]
	}
	return name
}
