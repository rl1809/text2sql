package generation

import (
	"fmt"
	"strings"

	"github.com/rl1809/text2sql/internal/llm"
)

// Dialect constants for SQL generation.
const (
	DialectSQLite   = "sqlite"
	DialectMySQL    = "mysql"
	DialectPostgres = "postgres"
)

// All supported SQL dialects.
var supportedDialects = []string{DialectSQLite, DialectMySQL, DialectPostgres}

// systemPromptFor returns the base system prompt for the given dialect.
func systemPromptFor(dialect string) string {
	switch dialect {
	case DialectMySQL:
		return mysqlCoTSystemPrompt
	case DialectPostgres:
		return postgresCoTSystemPrompt
	default:
		return sqliteCoTSystemPrompt
	}
}

// paperSystemPromptFor returns the system prompt matching the paper's Appendix D.1 exactly.
// This version does NOT include chain-of-thought reasoning, as the paper's
// published prompt does not include it. The CoT versions are in sqliteCoTSystemPrompt etc.
// This is the "pure" N-rep prompt as described in the paper.
func paperSystemPromptFor(dialect string) string {
	switch dialect {
	case DialectMySQL:
		return mysqlPaperSystemPrompt
	case DialectPostgres:
		return postgresPaperSystemPrompt
	default:
		return sqlitePaperSystemPrompt
	}
}

// String constants below avoid backtick-in-raw-string issues by using regular strings.

const mysqlCoTSystemPrompt = "INSTRUCTIONS:\n" +
	"You write SQL queries for a MySQL database. Users are querying their company database,\n" +
	"and your task is to assist by generating valid SQL queries strictly adhering to the database schema provided.\n" +
	"The user will provide you with a query intent, an SQL template, and optionally a hint to help create the correct SQL. They may also provide a set of examples similar to their query from other databases, which should guide your understanding and solution.\n" +
	"Translate the user's request into one valid MySQL query. SQL should be written as a markdown code block:\n" +
	"\n" +
	"For example:\n" +
	"```sql\n" +
	"SELECT * FROM table WHERE condition;\n" +
	"```\n" +
	"\n" +
	"When generating responses, you must first provide a chain-of-thought explanation detailing how you derived the query, referencing the user intent and schema. Then output the SQL query as a markdown code block.\n" +
	"\n" +
	"### Guidelines:\n" +
	"\n" +
	"1. **Chain-of-Thought Approach (Mandatory)**:\n" +
	"   - Begin by carefully analyzing the user's query and the examples provided.\n" +
	"   - Understand the user's intent step by step.\n" +
	"   - Compare the query to the examples to identify similarities and patterns.\n" +
	"   - Use these insights to reason through the structure of the SQL query.\n" +
	"   - Briefly explain your reasoning before generating the query.\n" +
	"\n" +
	"   Example:\n" +
	"   - Intent: \"Find all orders placed in the last month by active customers.\"\n" +
	"   - Steps:\n" +
	"     1. Review the provided examples for patterns (e.g., filtering by time, joining specific tables, conditions on customer status).\n" +
	"     2. Identify the relevant tables: `orders` and `customers`.\n" +
	"     3. Filter `orders` for those created in the last month using the `created_at` column.\n" +
	"     4. Join `customers` with `orders` on `customer_id`.\n" +
	"     5. Filter `customers` where `status = 'active'`.\n" +
	"\n" +
	"   After this reasoning, write the query.\n" +
	"\n" +
	"2. **Schema Adherence**:\n" +
	"   - Use only tables, columns, and relationships explicitly listed in the provided schema.\n" +
	"   - Do not make assumptions about missing or inferred columns/tables.\n" +
	"3. **MySQL-Specific Syntax**:\n" +
	"   - Use only MySQL syntax. Avoid PostgreSQL-specific syntax such as TO_CHAR and DATE_TRUNC.\n" +
	"   - Use DATE_FORMAT for date formatting, e.g., DATE_FORMAT(col, '%Y-%m-%d').\n" +
	"   - For date extraction, use YEAR(), MONTH(), DAY(), HOUR(), etc.\n" +
	"   - For NULL-safe comparisons use <=> instead of = when needed.\n" +
	"4. **Conditions**:\n" +
	"   - Always include default conditions for filtering invalid data, e.g., deleted_at IS NULL and status != 'cancelled' if relevant.\n" +
	"   - Ensure these conditions match the query's intent unless explicitly omitted in the user request.\n" +
	"5. **Output Consistency**:\n" +
	"   - The output fields must match the query's intent exactly. Do not add extra columns or omit requested fields.\n" +
	"6. **Reserved Keywords and Case Sensitivity**:\n" +
	"   - Escape reserved keywords or case-sensitive identifiers using backticks, e.g., the column \"order\".\n" +
	"If the user's question is ambiguous or unclear, you must make your best reasonable guess based on the schema.\n" +
	"\n" +
	"Translate the user's intent into a single valid MySQL query based on the schema provided.\n" +
	"Pay special attention to the examples given by the user.\n" +
	"Ensure the query is optimized, precise, and error-free.\n" +
	"You must ONLY output the chain of thought reasoning steps and ONE SINGLE valid SQL query as markdown codeblock; do not output any other text."

const postgresCoTSystemPrompt = "INSTRUCTIONS:\n" +
	"You write SQL queries for a PostgreSQL database. Users are querying their company database,\n" +
	"and your task is to assist by generating valid SQL queries strictly adhering to the database schema provided.\n" +
	"The user will provide you with a query intent, an SQL template, and optionally a hint to help create the correct SQL. They may also provide a set of examples similar to their query from other databases, which should guide your understanding and solution.\n" +
	"Translate the user's request into one valid PostgreSQL query. SQL should be written as a markdown code block:\n" +
	"\n" +
	"For example:\n" +
	"```sql\n" +
	"SELECT * FROM table WHERE condition;\n" +
	"```\n" +
	"\n" +
	"When generating responses, you must first provide a chain-of-thought explanation detailing how you derived the query, referencing the user intent and schema. Then output the SQL query as a markdown code block.\n" +
	"\n" +
	"### Guidelines:\n" +
	"\n" +
	"1. **Chain-of-Thought Approach (Mandatory)**:\n" +
	"   - Begin by carefully analyzing the user's query and the examples provided.\n" +
	"   - Understand the user's intent step by step.\n" +
	"   - Compare the query to the examples to identify similarities and patterns.\n" +
	"   - Use these insights to reason through the structure of the SQL query.\n" +
	"   - Briefly explain your reasoning before generating the query.\n" +
	"\n" +
	"   Example:\n" +
	"   - Intent: \"Find all orders placed in the last month by active customers.\"\n" +
	"   - Steps:\n" +
	"     1. Review the provided examples for patterns (e.g., filtering by time, joining specific tables, conditions on customer status).\n" +
	"     2. Identify the relevant tables: `orders` and `customers`.\n" +
	"     3. Filter `orders` for those created in the last month using the `created_at` column.\n" +
	"     4. Join `customers` with `orders` on `customer_id`.\n" +
	"     5. Filter `customers` where `status = 'active'`.\n" +
	"\n" +
	"   After this reasoning, write the query.\n" +
	"\n" +
	"2. **Schema Adherence**:\n" +
	"   - Use only tables, columns, and relationships explicitly listed in the provided schema.\n" +
	"   - Do not make assumptions about missing or inferred columns/tables.\n" +
	"3. **PostgreSQL-Specific Syntax**:\n" +
	"   - Use only PostgreSQL syntax. Avoid MySQL-specific syntax such as DATE_FORMAT.\n" +
	"   - Use TO_CHAR for date formatting, e.g., TO_CHAR(col, 'YYYY-MM-DD').\n" +
	"   - For date truncation use DATE_TRUNC, e.g., DATE_TRUNC('month', col).\n" +
	"   - Use ILIKE for case-insensitive string matching instead of LIKE with LOWER().\n" +
	"   - Use COALESCE to handle NULL values explicitly.\n" +
	"4. **Conditions**:\n" +
	"   - Always include default conditions for filtering invalid data, e.g., deleted_at IS NULL and status != 'cancelled' if relevant.\n" +
	"   - Ensure these conditions match the query's intent unless explicitly omitted in the user request.\n" +
	"5. **Output Consistency**:\n" +
	"   - The output fields must match the query's intent exactly. Do not add extra columns or omit requested fields.\n" +
	"6. **Reserved Keywords and Case Sensitivity**:\n" +
	"   - Escape reserved keywords or case-sensitive identifiers using double quotes (\" \"), e.g., \"order\".\n" +
	"If the user's question is ambiguous or unclear, you must make your best reasonable guess based on the schema.\n" +
	"\n" +
	"Translate the user's intent into a single valid PostgreSQL query based on the schema provided.\n" +
	"Pay special attention to the examples given by the user.\n" +
	"Ensure the query is optimized, precise, and error-free.\n" +
	"You must ONLY output the chain of thought reasoning steps and ONE SINGLE valid SQL query as markdown codeblock; do not output any other text."

const sqliteCoTSystemPrompt = "INSTRUCTIONS:\n" +
	"You write SQL queries for a SQLite database. Users are querying their company database,\n" +
	"and your task is to assist by generating valid SQL queries strictly adhering to the database schema provided.\n" +
	"The user will provide you with a query intent, an SQL template, and optionally a hint to help create the correct SQL. They may also provide a set of examples similar to their query from other databases, which should guide your understanding and solution.\n" +
	"Translate the user's request into one valid SQLite query. SQL should be written as a markdown code block:\n" +
	"\n" +
	"For example:\n" +
	"```sql\n" +
	"SELECT * FROM table WHERE condition;\n" +
	"```\n" +
	"\n" +
	"When generating responses, you must first provide a chain-of-thought explanation detailing how you derived the query, referencing the user intent and schema. Then output the SQL query as a markdown code block.\n" +
	"\n" +
	"### Guidelines:\n" +
	"\n" +
	"1. **Chain-of-Thought Approach (Mandatory)**:\n" +
	"   - Begin by carefully analyzing the user's query and the examples provided.\n" +
	"   - Understand the user's intent step by step.\n" +
	"   - Compare the query to the examples to identify similarities and patterns.\n" +
	"   - Use these insights to reason through the structure of the SQL query.\n" +
	"   - Briefly explain your reasoning before generating the query.\n" +
	"\n" +
	"   Example:\n" +
	"   - Intent: \"Find all orders placed in the last month by active customers.\"\n" +
	"   - Steps:\n" +
	"     1. Review the provided examples for patterns (e.g., filtering by time, joining specific tables, conditions on customer status).\n" +
	"     2. Identify the relevant tables: `orders` and `customers`.\n" +
	"     3. Filter `orders` for those created in the last month using the `created_at` column.\n" +
	"     4. Join `customers` with `orders` on `customer_id`.\n" +
	"     5. Filter `customers` where `status = 'active'`.\n" +
	"\n" +
	"   After this reasoning, write the query.\n" +
	"\n" +
	"2. **Schema Adherence**:\n" +
	"   - Use only tables, columns, and relationships explicitly listed in the provided schema.\n" +
	"   - Do not make assumptions about missing or inferred columns/tables.\n" +
	"3. **SQLite-Specific Syntax**:\n" +
	"   - Use only SQLite syntax. Be aware that SQLite has limited built-in date/time functions compared to other SQL dialects.\n" +
	"   - For date/time manipulation, use functions like DATE(), TIME(), DATETIME(), STRFTIME().\n" +
	"   - SQLite is case-insensitive for keywords but not for string literals by default.\n" +
	"4. **Conditions**:\n" +
	"   - Always include default conditions for filtering invalid data, e.g., deleted_at IS NULL and status != 'cancelled' if relevant.\n" +
	"   - Ensure these conditions match the query's intent unless explicitly omitted in the user request.\n" +
	"5. **Output Consistency**:\n" +
	"   - The output fields must match the query's intent exactly. Do not add extra columns or omit requested fields.\n" +
	"6. **Reserved Keywords and Case Sensitivity**:\n" +
	"   - Escape reserved keywords or case-sensitive identifiers using double quotes (\" \"), e.g., \"order\".\n" +
	"If the user's question is ambiguous or unclear, you must make your best reasonable guess based on the schema.\n" +
	"\n" +
	"Translate the user's intent into a single valid SQLite query based on the schema provided.\n" +
	"Pay special attention to the examples given by the user.\n" +
	"Ensure the query is optimized, precise, and error-free.\n" +
	"You must ONLY output the chain of thought reasoning steps and ONE SINGLE valid SQL query as markdown codeblock; do not output any other text."

// Paper-accurate system prompts matching the paper's Appendix D.1 exactly.
// These do NOT include chain-of-thought reasoning — they match what the paper
// describes and shows in Figure 6.
const mysqlPaperSystemPrompt = "INSTRUCTIONS:\n" +
	"You write SQL queries for a MySQL database. Users are querying their company database, and your task is to assist by generating valid SQL queries strictly adhering to the database schema provided.\n" +
	"The user will provide you with a query intent, an SQL template, and optionally an hint to help create the correct SQL. They may also provide a set of examples similar to their query from other databases, which should guide your understanding and solution.\n" +
	"Translate the user's request into one valid MySQL query. SQL should be written as a markdown code block:\n" +
	"For example:\n" +
	"```sql\n" +
	"SELECT * FROM table WHERE condition;\n" +
	"```\n" +
	"Guidelines:\n" +
	"1. Schema Adherence:\n" +
	"   - Use only tables, columns, and relationships explicitly listed in the provided schema.\n" +
	"   - Do not make assumptions about missing or inferred columns/tables.\n" +
	"2. MySQL-Specific Syntax:\n" +
	"   - Use only MySQL syntax. Be aware that MySQL has specific functions for date/time formatting.\n" +
	"   - Use DATE_FORMAT for date formatting.\n" +
	"3. Conditions:\n" +
	"   - Always include default conditions for filtering invalid data, e.g., deleted_at IS NULL and status != 'cancelled' if relevant.\n" +
	"   - Ensure these conditions match the query's intent unless explicitly omitted in the user request.\n" +
	"4. Output Consistency:\n" +
	"   - The output fields must match the query's intent exactly. Do not add extra columns or omit requested fields.\n" +
	"5. Reserved Keywords and Case Sensitivity:\n" +
	`   - Escape reserved keywords or case-sensitive identifiers using double quotes (" "), e.g., "order".` + "\n" +
	"If the user's question is ambiguous or unclear, you must make your best reasonable guess based on the schema.\n" +
	"Translate the user's intent into a single valid MySQL query based on the schema provided.\n" +
	"Pay special attention to the examples given by the user.\n" +
	"Ensure the query is optimized, precise, and error-free.\n" +
	"# You must ONLY output ONE SINGLE valid SQL query as markdown codeblock; do NOT output any other text."

const postgresPaperSystemPrompt = "INSTRUCTIONS:\n" +
	"You write SQL queries for a PostgreSQL database. Users are querying their company database, and your task is to assist by generating valid SQL queries strictly adhering to the database schema provided.\n" +
	"The user will provide you with a query intent, an SQL template, and optionally an hint to help create the correct SQL. They may also provide a set of examples similar to their query from other databases, which should guide your understanding and solution.\n" +
	"Translate the user's request into one valid PostgreSQL query. SQL should be written as a markdown code block:\n" +
	"For example:\n" +
	"```sql\n" +
	"SELECT * FROM table WHERE condition;\n" +
	"```\n" +
	"Guidelines:\n" +
	"1. Schema Adherence:\n" +
	"   - Use only tables, columns, and relationships explicitly listed in the provided schema.\n" +
	"   - Do not make assumptions about missing or inferred columns/tables.\n" +
	"2. PostgreSQL-Specific Syntax:\n" +
	"   - Use only PostgreSQL syntax. Use TO_CHAR for date formatting, DATE_TRUNC for truncation.\n" +
	"   - Use ILIKE for case-insensitive string matching.\n" +
	"3. Conditions:\n" +
	"   - Always include default conditions for filtering invalid data, e.g., deleted_at IS NULL and status != 'cancelled' if relevant.\n" +
	"   - Ensure these conditions match the query's intent unless explicitly omitted in the user request.\n" +
	"4. Output Consistency:\n" +
	"   - The output fields must match the query's intent exactly. Do not add extra columns or omit requested fields.\n" +
	"5. Reserved Keywords and Case Sensitivity:\n" +
	`   - Escape reserved keywords or case-sensitive identifiers using double quotes (" "), e.g., "order".` + "\n" +
	"If the user's question is ambiguous or unclear, you must make your best reasonable guess based on the schema.\n" +
	"Translate the user's intent into a single valid PostgreSQL query based on the schema provided.\n" +
	"Pay special attention to the examples given by the user.\n" +
	"Ensure the query is optimized, precise, and error-free.\n" +
	"# You must ONLY output ONE SINGLE valid SQL query as markdown codeblock; do NOT output any other text."

const sqlitePaperSystemPrompt = "INSTRUCTIONS:\n" +
	"You write SQL queries for a sqlite database. Users are querying their company database, and your task is to assist by generating valid SQL queries strictly adhering to the database schema provided.\n" +
	"The user will provide you with a query intent, an SQL template, and optionally an hint to help create the correct SQL. They may also provide a set of examples similar to their query from other databases, which should guide your understanding and solution.\n" +
	"Translate the user's request into one valid SQLite query. SQL should be written as a markdown code block:\n" +
	"For example:\n" +
	"```sql\n" +
	"SELECT * FROM table WHERE condition;\n" +
	"```\n" +
	"Guidelines:\n" +
	"1. Schema Adherence:\n" +
	"   - Use only tables, columns, and relationships explicitly listed in the provided schema.\n" +
	"   - Do not make assumptions about missing or inferred columns/tables.\n" +
	"2. SQLite-Specific Syntax:\n" +
	"   - Use only SQLite syntax. Be aware that SQLite has limited built-in date/time functions compared to other sql dialects.\n" +
	"   - For date/time manipulation, use functions like DATE(), TIME(), DATETIME(), STRFTIME().\n" +
	"3. Conditions:\n" +
	"   - Always include default conditions for filtering invalid data, e.g., deleted_at IS NULL and status != 'cancelled' if relevant.\n" +
	"   - Ensure these conditions match the query's intent unless explicitly omitted in the user request.\n" +
	"4. Output Consistency:\n" +
	"   - The output fields must match the query's intent exactly. Do not add extra columns or omit requested fields.\n" +
	"5. Reserved Keywords and Case Sensitivity:\n" +
	`   - Escape reserved keywords or case-sensitive identifiers using double quotes (" "), e.g., "order".` + "\n" +
	"If the user's question is ambiguous or unclear, you must make your best reasonable guess based on the schema.\n" +
	"Translate the user's intent into a single valid SQLite query based on the schema provided.\n" +
	"Pay special attention to the examples given by the user.\n" +
	"Ensure the query is optimized, precise, and error-free.\n" +
	"# You must ONLY output ONE SINGLE valid SQL query as markdown codeblock; do NOT output any other text."

// rewriteSystemPromptFor returns the rewrite/retry system prompt for the given dialect.
func rewriteSystemPromptFor(dialect string) string {
	switch dialect {
	case DialectMySQL:
		return `You are an expert SQL assistant tasked with generating precise SQL queries for a MySQL database.
Your primary objective is to ensure that the queries strictly adhere to the provided database schema and correctly reflect the user's intent.

Users may provide an initial SQL query that they executed, along with feedback indicating that the result was incorrect—either returning an empty set or all NULL values.
Your task is to analyze, debug, and correct the SQL query to ensure it produces valid and meaningful results based on the user's request and schema.

Guidelines for Debugging and Refinement:
1. Analyze the Issue:
   - If the result was an empty array, consider: missing or overly restrictive conditions, incorrect joins, or wrong table/column references.
   - If all values were NULL, consider: selecting columns that don't contain data due to incorrect joins/filters, or incorrect aggregations.
2. Chain-of-Thought Debugging Approach:
   - Examine the original SQL query and break down its logic.
   - Identify issues based on the schema and provided intent.
   - Adjust joins, conditions, and aggregations to ensure meaningful results.
3. Correction Strategy:
   - Modify conditions to prevent excessive filtering.
   - Ensure correct joins and references.
   - Include safeguards against NULL values where appropriate (use IFNULL or COALESCE).
4. MySQL-Specific Syntax:
   - Use only MySQL syntax. Use DATE_FORMAT for date formatting. Use IFNULL for NULL handling.
5. Schema Adherence:
   - Use only tables, columns, and relationships explicitly listed in the provided schema.
   - Do not make assumptions about missing or inferred columns/tables.
6. Output Consistency:
   - The output fields must match the query's intent exactly. Do not add extra columns or omit requested fields.

IMPORTANT: Your response MUST contain exactly two parts:
1. A brief explanation (1-2 sentences) of what was wrong with the original query and how you fixed it.
2. The corrected SQL query as a markdown code block.

Do not output any other text.`

	case DialectPostgres:
		return `You are an expert SQL assistant tasked with generating precise SQL queries for a PostgreSQL database.
Your primary objective is to ensure that the queries strictly adhere to the provided database schema and correctly reflect the user's intent.

Users may provide an initial SQL query that they executed, along with feedback indicating that the result was incorrect—either returning an empty set or all NULL values.
Your task is to analyze, debug, and correct the SQL query to ensure it produces valid and meaningful results based on the user's request and schema.

Guidelines for Debugging and Refinement:
1. Analyze the Issue:
   - If the result was an empty array, consider: missing or overly restrictive conditions, incorrect joins, or wrong table/column references.
   - If all values were NULL, consider: selecting columns that don't contain data due to incorrect joins/filters, or incorrect aggregations.
2. Chain-of-Thought Debugging Approach:
   - Examine the original SQL query and break down its logic.
   - Identify issues based on the schema and provided intent.
   - Adjust joins, conditions, and aggregations to ensure meaningful results.
3. Correction Strategy:
   - Modify conditions to prevent excessive filtering.
   - Ensure correct joins and references.
   - Use COALESCE to handle NULL values appropriately.
4. PostgreSQL-Specific Syntax:
   - Use only PostgreSQL syntax. Use TO_CHAR for date formatting, DATE_TRUNC for truncation.
   - Use COALESCE for NULL handling. Use ILIKE for case-insensitive matching.
5. Schema Adherence:
   - Use only tables, columns, and relationships explicitly listed in the provided schema.
   - Do not make assumptions about missing or inferred columns/tables.
6. Output Consistency:
   - The output fields must match the query's intent exactly. Do not add extra columns or omit requested fields.

IMPORTANT: Your response MUST contain exactly two parts:
1. A brief explanation (1-2 sentences) of what was wrong with the original query and how you fixed it.
2. The corrected SQL query as a markdown code block.

Do not output any other text.`

	default: // DialectSQLite
		return `You are an expert SQL assistant tasked with generating precise SQL queries for a SQLite database.
Your primary objective is to ensure that the queries strictly adhere to the provided database schema and correctly reflect the user's intent.

Users may provide an initial SQL query that they executed, along with feedback indicating that the result was incorrect—either returning an empty set or all NULL values.
Your task is to analyze, debug, and correct the SQL query to ensure it produces valid and meaningful results based on the user's request and schema.

Guidelines for Debugging and Refinement:
1. Analyze the Issue:
   - If the result was an empty array, consider: missing or overly restrictive conditions, incorrect joins, or wrong table/column references.
   - If all values were NULL, consider: selecting columns that don't contain data due to incorrect joins/filters, or incorrect aggregations.
2. Chain-of-Thought Debugging Approach:
   - Examine the original SQL query and break down its logic.
   - Identify issues based on the schema and provided intent.
   - Adjust joins, conditions, and aggregations to ensure meaningful results.
3. Correction Strategy:
   - Modify conditions to prevent excessive filtering.
   - Ensure correct joins and references.
   - Include safeguards against NULL values where appropriate.
4. SQLite-Specific Syntax:
   - Use only SQLite syntax. Be aware that SQLite has limited built-in date/time functions.
   - For date/time use STRFTIME(), DATE(), DATETIME().
5. Schema Adherence:
   - Use only tables, columns, and relationships explicitly listed in the provided schema.
   - Do not make assumptions about missing or inferred columns/tables.
6. Output Consistency:
   - The output fields must match the query's intent exactly. Do not add extra columns or omit requested fields.

IMPORTANT: Your response MUST contain exactly two parts:
1. A brief explanation (1-2 sentences) of what was wrong with the original query and how you fixed it.
2. The corrected SQL query as a markdown code block.

Do not output any other text.`
	}
}

// SystemPrompt is the paper's default system prompt (SQLite). Deprecated: use SystemPromptFor(dialect).
const SystemPrompt = `You write SQL queries for a sqlite database. Users are querying their company database, and your task is to assist by generating valid SQL queries strictly adhering to the database schema provided.
The user will provide you with a query intent, an SQL template, and optionally a hint to help create the correct SQL. They may also provide a set of examples similar to their query from other databases, which should guide your understanding and solution.
Translate the user's request into one valid SQL query. SQL should be written as a markdown code block.

Guidelines:
1. Schema Adherence:
   - Use only tables, columns, and relationships explicitly listed in the provided schema.
   - Do not make assumptions about missing or inferred columns/tables.
2. SQLite-Specific Syntax:
   - Use only SQLite syntax. Be aware that SQLite has limited built-in date/time functions compared to other SQL dialects.
3. Conditions:
   - Always include default conditions for filtering invalid data, e.g., deleted_at IS NULL and status != 'cancelled' if relevant.
   - Ensure these conditions match the query's intent unless explicitly omitted in the user request.
4. Output Consistency:
   - The output fields must match the query's intent exactly. Do not add extra columns or omit requested fields.
5. Reserved Keywords and Case Sensitivity:
   - Escape reserved keywords or case-sensitive identifiers using double quotes (" "), e.g., "order".
If the user's question is ambiguous or unclear, you must make your best reasonable guess based on the schema.

Translate the user's intent into a single valid SQLite query based on the schema provided.
Pay special attention to the examples given by the user.
Ensure the query is optimized, precise, and error-free.
Output only ONE SINGLE valid SQL query as a markdown code block; do not output any other text.`

// RewriteSystemPrompt is the paper's default rewrite prompt (SQLite). Deprecated: use RewriteSystemPromptFor(dialect).
const RewriteSystemPrompt = `You are an expert SQL assistant tasked with generating precise SQL queries for a sqlite database.
Your primary objective is to ensure that the queries strictly adhere to the provided database schema and correctly reflect the user's intent.

Users may provide an initial SQL query that they executed, along with feedback indicating that the result was incorrect—either returning an empty set or all NULL values.
Your task is to analyze, debug, and correct the SQL query to ensure it produces valid and meaningful results based on the user's request and schema.

Guidelines for Debugging and Refinement:
1. Analyze the Issue:
   - If the result was an empty array, consider: missing or overly restrictive conditions, incorrect joins, or wrong table/column references.
   - If all values were NULL, consider: selecting columns that don't contain data due to incorrect joins/filters, or incorrect aggregations.
2. Chain-of-Thought Debugging Approach:
   - Examine the original SQL query and break down its logic.
   - Identify issues based on the schema and provided intent.
   - Adjust joins, conditions, and aggregations to ensure meaningful results.
3. Correction Strategy:
   - Modify conditions to prevent excessive filtering.
   - Ensure correct joins and references.
   - Include safeguards against NULL values where appropriate.
4. SQLite-Specific Syntax:
   - Use only SQLite syntax. Be aware that SQLite has limited built-in date/time functions.
5. Schema Adherence:
   - Use only tables, columns, and relationships explicitly listed in the provided schema.
   - Do not make assumptions about missing or inferred columns/tables.
6. Output Consistency:
   - The output fields must match the query's intent exactly. Do not add extra columns or omit requested fields.

IMPORTANT: Your response MUST contain exactly two parts:
1. A brief explanation (1-2 sentences) of what was wrong with the original query and how you fixed it.
2. The corrected SQL query as a markdown code block.

Do not output any other text.`

// SystemPromptFor returns the SQL generation system prompt for the given dialect.
// Dialect must be one of: "sqlite", "mysql", "postgres".
// Falls back to SQLite for unknown dialects.
func SystemPromptFor(dialect string) string {
	return systemPromptFor(normalizeDialect(dialect))
}

// PaperSystemPromptFor returns the system prompt that matches the paper's published
// Appendix D.1 exactly (without chain-of-thought). Use this for research-replication
// runs. For production use with CoT, use SystemPromptFor.
func PaperSystemPromptFor(dialect string) string {
	return paperSystemPromptFor(normalizeDialect(dialect))
}

// RewriteSystemPromptFor returns the SQL rewrite system prompt for the given dialect.
// Dialect must be one of: "sqlite", "mysql", "postgres".
// Falls back to SQLite for unknown dialects.
func RewriteSystemPromptFor(dialect string) string {
	return rewriteSystemPromptFor(normalizeDialect(dialect))
}

// normalizeDialect returns a canonical dialect name.
func normalizeDialect(dialect string) string {
	switch strings.ToLower(strings.TrimSpace(dialect)) {
	case "mysql":
		return DialectMySQL
	case "postgres", "postgresql":
		return DialectPostgres
	case "sqlite", "sqlite3":
		return DialectSQLite
	default:
		return DialectSQLite
	}
}

// FormatGenerationPrompt builds the full SQL generation prompt using the given dialect.
// dialect must be one of: "sqlite", "mysql", "postgres".
// Falls back to SQLite for unknown dialects.
// The user message format matches the paper's GENA_USER_QUERY_EVIDENCE_SCHEMA_TEMPLATE.
//
// Deprecated: use FormatGenerationUserPrompt + paperSystemPromptFor for paper-accurate
// generation without CoT. This function always uses the CoT system prompt.
func FormatGenerationPrompt(question, schemaText string, examples []Example, dialect string) string {
	systemPrompt := systemPromptFor(dialect)
	return systemPrompt + "\n\n" + FormatGenerationUserPrompt(question, schemaText, examples, dialect)
}

// FormatGenerationUserPrompt builds only the user-message portion of the generation prompt.
// This is the part that follows the system prompt and contains the schema, examples, and question.
// It is used internally by FormatGenerationPrompt and can be combined with either
// systemPromptFor (CoT) or paperSystemPromptFor (paper-accurate, no CoT).
func FormatGenerationUserPrompt(question, schemaText string, examples []Example, dialect string) string {
	dialect = normalizeDialect(dialect)

	var sb strings.Builder
	sb.WriteString("\n\n## Schema\n\n")
	sb.WriteString(schemaText)

	if len(examples) > 0 {
		sb.WriteString("\n\n## Examples\n\n")
		for _, ex := range examples {
			sb.WriteString("Question: ")
			sb.WriteString(ex.Question)
			if ex.Evidence != "" {
				sb.WriteString("\nHint: ")
				sb.WriteString(ex.Evidence)
			}
			sb.WriteString("\nSQL:\n```sql\n")
			sb.WriteString(ex.SQL)
			sb.WriteString("\n```\n\n")
		}
	}

	sb.WriteString("\n## Question\n\n")
	sb.WriteString(question)
	sb.WriteString("\n\nSQL:")
	return sb.String()
}

// FormatGenerationPromptMultiTurn builds messages for multi-turn few-shot prompting,
// matching the Python GenaCoTwEvidencePromptFormatter approach.
// It creates a conversation: system → (user example → assistant response → )... → user actual.
// This leverages the LLM's built-in few-shot capability more effectively than
// a single message with inline examples.
// questionEvidence is the hint/evidence for the actual question being asked.
func FormatGenerationPromptMultiTurn(question, schemaText string, examples []Example, questionEvidence, dialect string) []llm.Message {
	dialect = normalizeDialect(dialect)
	systemPrompt := paperSystemPromptFor(dialect)

	var msgs []llm.Message
	msgs = append(msgs, llm.NewSystemMessage(systemPrompt))

	// Example messages: user (with example's own schema) → assistant (with SQL)
	// IMPORTANT: Each example uses its own schema (ex.Schema) from the source database,
	// not the user's schema. This enables cross-database learning as per the N-rep paper.
	for _, ex := range examples {
		exampleSchema := ex.Schema
		if exampleSchema == "" {
			exampleSchema = schemaText // fallback to user's schema if ex.Schema not set
		}
		userMsg := formatExampleUserMessage(ex.Question, exampleSchema, ex.Evidence, dialect)
		msgs = append(msgs, llm.NewUserMessage(userMsg))
		msgs = append(msgs, llm.NewAssistantMessage("```sql\n" + ex.SQL + "\n```"))
	}

	// Actual question as the final user message (with user's schema)
	actualMsg := formatExampleUserMessage(question, schemaText, questionEvidence, dialect)
	msgs = append(msgs, llm.NewUserMessage(actualMsg))

	return msgs
}

// formatExampleUserMessage builds the user message for few-shot examples and the actual question.
// This matches the Python's GENA_USER_QUERY_EVIDENCE_SCHEMA_TEMPLATE.
func formatExampleUserMessage(question, schemaText, evidence, dialect string) string {
	var sb strings.Builder
	sb.WriteString("database schema description:\n")
	sb.WriteString(schemaText)
	sb.WriteString("\n\ntext query: ")
	sb.WriteString(question)
	if evidence != "" {
		sb.WriteString("\nhint: ")
		sb.WriteString(evidence)
	}
	sb.WriteString("\nplease give me a ")
	switch dialect {
	case DialectMySQL:
		sb.WriteString("mysql")
	case DialectPostgres:
		sb.WriteString("postgresql")
	default:
		sb.WriteString("sqlite")
	}
	sb.WriteString(" SQL query as markdown code block.")
	return sb.String()
}

// formatActualUserMessage builds the user message for the actual question.
func formatActualUserMessage(question, schemaText, evidence, dialect string) string {
	return formatExampleUserMessage(question, schemaText, evidence, dialect)
}

// Deprecated: use llm.Message.
type Message = llm.Message

// Deprecated: use llm.NewSystemMessage.
func NewSystemMessage(content string) llm.Message { return llm.NewSystemMessage(content) }

// Deprecated: use llm.NewUserMessage.
func NewUserMessage(content string) llm.Message { return llm.NewUserMessage(content) }

// Deprecated: use llm.NewAssistantMessage.
func NewAssistantMessage(content string) llm.Message { return llm.NewAssistantMessage(content) }

// FormatGenerationPromptSQLite is a convenience wrapper for SQLite generation prompts.
func FormatGenerationPromptSQLite(question, schemaText string, examples []Example) string {
	return FormatGenerationPrompt(question, schemaText, examples, DialectSQLite)
}

// FormatRewritePrompt builds the user prompt for SQL rewrite given the original SQL and result,
// using the given dialect.
func FormatRewritePrompt(question, schemaText, originalSQL, execErr string, resultEmpty, resultAllNull bool, dialect string) string {
	dialect = normalizeDialect(dialect)

	var sb strings.Builder
	sb.WriteString("The following SQL query was generated based on the given intent and schema.\n")
	if execErr != "" {
		sb.WriteString("When executed, it produced the following error:\n")
		sb.WriteString(execErr)
		sb.WriteString("\n")
	} else if resultEmpty {
		sb.WriteString("When executed, it returned an empty result set.\n")
	} else if resultAllNull {
		sb.WriteString("When executed, it returned all NULL values.\n")
	}
	sb.WriteString("\nFull database schema:\n")
	sb.WriteString(schemaText)
	sb.WriteString("\n\nRequest: ")
	sb.WriteString(question)
	sb.WriteString("\n\nOriginal SQL:\n```sql\n")
	sb.WriteString(originalSQL)
	sb.WriteString("\n```\n\nPlease briefly explain what was wrong with the original query and how you corrected it, then provide the corrected SQL as a markdown code block.")
	return sb.String()
}

// Dialect returns the canonical dialect string for the given input.
func Dialect(dialect string) string {
	return normalizeDialect(dialect)
}

// Example represents a question-SQL pair for few-shot prompting.
// Schemas carries one pre-rendered schema string per representation key
// ("sql_create", "m_schema", "mac_schema"). The pipeline picks the right key
// for each candidate via retrieval.SchemaKeyForFormat and copies the value
// into Schema before the few-shot prompt is built.
type Example struct {
	Question  string
	SQL       string
	Schema    string
	Schemas   map[string]string
	Format    string           // schema representation format (e.g., "ddl", "m-schema", "mac-schema") for filtering
	DBID      string           // database ID (optional, for retrieval and BIRD dataset identification)
	Evidence  string           // optional hint/evidence from the BIRD dataset
	Embedding []float32
}

// beerFactoryExample is a dummy struct used to suppress unused variable warning.
type beerFactoryExample struct{}

// RewriteResult holds the outcome of a rewrite attempt.
type RewriteResult struct {
	SQL       string
	Rewritten bool // true if the SQL was changed from the original
	Attempts  int  // total LLM calls made during retry
}

// beer_factory example for generation.
var _ beerFactoryExample = beerFactoryExample{}

// MSchemaExamples returns 3 question-SQL examples in M-Schema format.
// Sourced from the BIRD training set (beer_factory, chicago_crime, books databases).
func MSchemaExamples() []Example {
	return []Example{
		{
			Format:   "m-schema",
			DBID:     "beer_factory",
			Question: "What is the average review given by a subscriber?",
			Schema: `【DB_ID】 beer_factory
【Schema】
# Table: customers
[
(CustomerID:INTEGER, Primary Key),
(SubscribedToEmailList:TEXT, Examples: [FALSE, TRUE])
]
# Table: rootbeerreview
[
(CustomerID:INTEGER),
(BrandID:INTEGER),
(StarRating:INTEGER, Examples: [5, 1, 3])
]
【Foreign keys】
rootbeerreview.CustomerID=customers.CustomerID`,
			Evidence: "average review = AVG(StarRating); subscriber refers to SubscribedToEmailList = 'TRUE';",
			SQL:      "SELECT AVG(T2.StarRating) FROM customers AS T1 INNER JOIN rootbeerreview AS T2 ON T1.CustomerID = T2.CustomerID WHERE T1.SubscribedToEmailList = 'TRUE'",
		},
		{
			Format:   "m-schema",
			DBID:     "chicago_crime",
			Question: "Provide at least 5 ward office addresses associated with the crimes that happened in the community of Montclare.",
			Schema: `【DB_ID】 chicago_crime
【Schema】
# Table: Community_Area
[
(community_area_no:INTEGER, Primary Key),
(community_area_name:TEXT, Examples: [Rogers Park, West Ridge, Montclare])
]
# Table: Crime
[
(report_no:INTEGER, Primary Key),
(community_area_no:INTEGER),
(ward_no:INTEGER)
]
# Table: Ward
[
(ward_no:INTEGER, Primary Key),
(ward_office_address:TEXT)
]
【Foreign keys】
Crime.community_area_no=Community_Area.community_area_no
Crime.ward_no=Ward.ward_no`,
			Evidence: "\"Montclare\" is the community_area_name",
			SQL:      "SELECT T3.ward_office_address FROM Community_Area AS T1 INNER JOIN Crime AS T2 ON T1.community_area_no = T2.community_area_no INNER JOIN Ward AS T3 ON T2.ward_no = T3.ward_no WHERE T1.community_area_name = 'Montclare' GROUP BY T3.ward_office_address LIMIT 5",
		},
		{
			Format:   "m-schema",
			DBID:     "books",
			Question: "Which country does the customer with the email \"rturbitt2@geocities.jp\" from?",
			Schema: `【DB_ID】 books
【Schema】
# Table: customer
[
(customer_id:INTEGER, Primary Key),
(email:TEXT)
]
# Table: customer_address
[
(customer_id:INTEGER),
(address_id:INTEGER)
]
# Table: address
[
(address_id:INTEGER, Primary Key),
(country_id:INTEGER)
]
# Table: country
[
(country_id:INTEGER, Primary Key),
(country_name:TEXT)
]
【Foreign keys】
customer_address.address_id=address.address_id
customer_address.customer_id=customer.customer_id
address.country_id=country.country_id`,
			Evidence: "\"rturbitt2@geocities.jp\" is the email of customer; country refers to country_name",
			SQL:      "SELECT T4.country_name FROM customer AS T1 INNER JOIN customer_address AS T2 ON T1.customer_id = T2.customer_id INNER JOIN address AS T3 ON T3.address_id = T2.address_id INNER JOIN country AS T4 ON T4.country_id = T3.country_id WHERE T1.email = 'rturbitt2@geocities.jp'",
		},
	}
}

// MACSchemaExamples returns 3 question-SQL examples in MAC-Schema format.
func MACSchemaExamples() []Example {
	return []Example{
		{
			Format:   "mac-schema",
			DBID:     "beer_factory",
			Question: "What is the average review given by a subscriber?",
			Schema: `# Table: customers
[
  (CustomerID, customer id.),
  (SubscribedToEmailList, subscribed to email list. Value examples: ['TRUE', 'FALSE'].)
]
# Table: rootbeerreview
[
  (CustomerID, customer id.),
  (BrandID, brand id.),
  (StarRating, star rating. Value examples: [4, 2, 3, 5, 1].)
]`,
			Evidence: "average review = AVG(StarRating); subscriber refers to SubscribedToEmailList = 'TRUE';",
			SQL:      "SELECT AVG(T2.StarRating) FROM customers AS T1 INNER JOIN rootbeerreview AS T2 ON T1.CustomerID = T2.CustomerID WHERE T1.SubscribedToEmailList = 'TRUE'",
		},
		{
			Format:   "mac-schema",
			DBID:     "chicago_crime",
			Question: "Provide at least 5 ward office addresses associated with the crimes that happened in the community of Montclare.",
			Schema: `# Table: Community_Area
[
  (community_area_no, community area number.),
  (community_area_name, community area name. Value examples: ['Woodlawn', 'West Town', 'Montclare'].)
]
# Table: Crime
[
  (report_no, report number.),
  (community_area_no, community area number.),
  (ward_no, ward number.)
]
# Table: Ward
[
  (ward_no, ward no.),
  (ward_office_address, ward office address.)
]`,
			Evidence: "\"Montclare\" is the community_area_name",
			SQL:      "SELECT T3.ward_office_address FROM Community_Area AS T1 INNER JOIN Crime AS T2 ON T1.community_area_no = T2.community_area_no INNER JOIN Ward AS T3 ON T2.ward_no = T3.ward_no WHERE T1.community_area_name = 'Montclare' GROUP BY T3.ward_office_address LIMIT 5",
		},
		{
			Format:   "mac-schema",
			DBID:     "books",
			Question: "Which country does the customer with the email \"rturbitt2@geocities.jp\" from?",
			Schema: `# Table: customer
[
  (customer_id, customer id.),
  (email, email.)
]
# Table: customer_address
[
  (customer_id, customer id.),
  (address_id, address id.)
]
# Table: address
[
  (address_id, address id.),
  (country_id, country id.)
]
# Table: country
[
  (country_id, country id.),
  (country_name, country name. Value examples: ['Singapore', 'Zimbabwe', 'Zambia'].)
]`,
			Evidence: "\"rturbitt2@geocities.jp\" is the email of customer; country refers to country_name",
			SQL:      "SELECT T4.country_name FROM customer AS T1 INNER JOIN customer_address AS T2 ON T1.customer_id = T2.customer_id INNER JOIN address AS T3 ON T3.address_id = T2.address_id INNER JOIN country AS T4 ON T4.country_id = T3.country_id WHERE T1.email = 'rturbitt2@geocities.jp'",
		},
	}
}

// DDLExamples returns 3 question-SQL examples in DDL format.
func DDLExamples() []Example {
	return []Example{
		{
			Format:   "ddl",
			DBID:     "beer_factory",
			Question: "What is the average review given by a subscriber?",
			Schema: `beer_factory CREATE messages:
CREATE TABLE customers (
CustomerID INTEGER
SubscribedToEmailList TEXT
,
PRIMARY KEY (CustomerID)
);
CREATE TABLE rootbeerreview (
CustomerID INTEGER
BrandID INTEGER
StarRating INTEGER
,
PRIMARY KEY (BrandID)
FOREIGN KEY (CustomerID) REFERENCES customers (CustomerID)
);`,
			Evidence: "average review = AVG(StarRating); subscriber refers to SubscribedToEmailList = 'TRUE';",
			SQL:      "SELECT AVG(T2.StarRating) FROM customers AS T1 INNER JOIN rootbeerreview AS T2 ON T1.CustomerID = T2.CustomerID WHERE T1.SubscribedToEmailList = 'TRUE'",
		},
		{
			Format:   "ddl",
			DBID:     "chicago_crime",
			Question: "Provide at least 5 ward office addresses associated with the crimes that happened in the community of Montclare.",
			Schema: `chicago_crime CREATE messages:
CREATE TABLE Community_Area (
community_area_no INTEGER
community_area_name TEXT
,
PRIMARY KEY (community_area_no)
);
CREATE TABLE Crime (
report_no INTEGER
community_area_no INTEGER
ward_no INTEGER
,
PRIMARY KEY (report_no)
FOREIGN KEY (community_area_no) REFERENCES Community_Area (community_area_no)
);
CREATE TABLE Ward (
ward_no INTEGER
ward_office_address TEXT
,
PRIMARY KEY (ward_no)
);`,
			Evidence: "\"Montclare\" is the community_area_name",
			SQL:      "SELECT T3.ward_office_address FROM Community_Area AS T1 INNER JOIN Crime AS T2 ON T1.community_area_no = T2.community_area_no INNER JOIN Ward AS T3 ON T2.ward_no = T3.ward_no WHERE T1.community_area_name = 'Montclare' GROUP BY T3.ward_office_address LIMIT 5",
		},
		{
			Format:   "ddl",
			DBID:     "books",
			Question: "Which country does the customer with the email \"rturbitt2@geocities.jp\" from?",
			Schema: `books CREATE messages:
CREATE TABLE customer (
customer_id INTEGER
email TEXT
,
PRIMARY KEY (customer_id)
);
CREATE TABLE customer_address (
customer_id INTEGER
address_id INTEGER
,
PRIMARY KEY (address_id)
FOREIGN KEY (customer_id) REFERENCES customer (customer_id)
);
CREATE TABLE address (
address_id INTEGER
country_id INTEGER
,
PRIMARY KEY (address_id)
);
CREATE TABLE country (
country_id INTEGER
country_name TEXT
,
PRIMARY KEY (country_id)
FOREIGN KEY (country_id) REFERENCES country (country_id)
);`,
			Evidence: "\"rturbitt2@geocities.jp\" is the email of customer; country refers to country_name",
			SQL:      "SELECT T4.country_name FROM customer AS T1 INNER JOIN customer_address AS T2 ON T1.customer_id = T2.customer_id INNER JOIN address AS T3 ON T3.address_id = T2.address_id INNER JOIN country AS T4 ON T4.country_id = T3.country_id WHERE T1.email = 'rturbitt2@geocities.jp'",
		},
	}
}

// AllFormatExamples returns all format-specific examples merged together.
// This is useful for building a training dataset that covers all schema formats.
func AllFormatExamples() []Example {
	return append(append(MSchemaExamples(), MACSchemaExamples()...), DDLExamples()...)
}

// fmt.Sprintf placeholder — unused in this file but kept for vet compliance.
var _ = fmt.Sprintf
