package linking

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rl1809/text2sql/internal/llm"
	"github.com/rl1809/text2sql/internal/representation"
	"github.com/rl1809/text2sql/internal/schema"
)

// SystemPrompt is the full schema linking system prompt from the paper (N-rep §4.1 + Appendix).
// It includes a mandatory chain-of-thought analysis step, recall-over-precision guidance,
// and explicit instructions for multi-step join paths, reference tables, and indirect relationships.
const SystemPrompt = `As an experienced and professional database administrator,
your task is to analyze a user question and a database schema to provide relevant information.
The database schema consists of table descriptions, each containing multiple column descriptions.
Your goal is to identify ALL tables and columns that might be needed to answer the user question.
These information will be used to write the SQL query to answer the user question.

[Instruction]
1. First, identify ALL tables that could possibly be related to answering the user question based on the evidence.
2. Include EVERY table that might potentially be needed for joining or data lookups, even if not explicitly mentioned in the question.
3. For each identified table, include ALL columns that might be used in any part of the query execution.
4. Consider the complete query execution path, including intermediate tables needed for joins.
5. The output should be in JSON format.

[Requirements]
1. PRIORITIZE RECALL OVER PRECISION - it is better to include too many tables and columns than to miss relevant ones.
2. If a table has less than or equal to 10 columns, mark it as "keep_all".
3. For tables with more than 10 columns, include any column that:
   - Could appear in any part of the SQL query (SELECT, FROM, WHERE, JOIN, GROUP BY, HAVING, ORDER BY clauses)
   - Might be used for any type of operation (filtering, aggregation, joining, sorting, grouping)
   - Has a name semantically related to ANY term in the question or evidence
   - Could potentially be used to link tables together (primary and foreign keys)
4. For ANY table that might be needed to establish a join path between important tables, ALWAYS include it.
5. If unsure about a table's relevance, INCLUDE IT. Err on the side of including more tables rather than missing potentially relevant ones.
6. Consider both direct and indirect relationships between entities:
   - Look for tables that serve as "reference" tables for entities mentioned in the question
   - Include tables that might contain supplementary information about the main entities
   - Include tables that might be needed to establish multi-step join paths
   - Include tables that could provide alternative or complementary data sources
7. Chain-of-Thought Approach (Mandatory):
   - Begin by identifying ALL entities, actions, and conditions mentioned in the user's question
   - For EACH entity, list ALL tables that might contain related information
   - For EACH pair of entities, identify ALL possible join paths and the tables involved
   - Consider ALL possible query formulations that could answer the question
   - Document your reasoning process before generating the final JSON

Here are some examples:
`

// SchemaFormat is an alias for representation.Format used in schema linking examples.
type SchemaFormat = representation.Format

// SchemaFormat constants for schema linking example lookup.
const (
	DDL       SchemaFormat = representation.DDL
	MSchema   SchemaFormat = representation.MSchema
	MACSchema SchemaFormat = representation.MACSchema
	Basic     SchemaFormat = representation.Basic
)

// BirdSchemaLinkExample is a few-shot demonstration for schema linking using real BIRD training data.
// It includes the schema rendered in multiple formats for flexible example selection.
type BirdSchemaLinkExample struct {
	DBID               string
	Question           string
	Evidence           string
	Expected           map[string][]string
	SchemaDescriptions map[SchemaFormat]string
}

// BIRDSchemaLinkExamples contains 3 real examples from the BIRD training set
// (beer_factory, chicago_crime, books), sourced from the official N-rep reference implementation.
// Each example includes all 4 schema formats used by schema linking.
var BIRDSchemaLinkExamples = []BirdSchemaLinkExample{
	{
		DBID: "beer_factory",
		Question: "What is the average review given by a subscriber?",
		Evidence: "average review = AVG(StarRating); subscriber refers to SubscribedToEmailList = 'TRUE';",
		Expected:  map[string][]string{"customers": {"CustomerID", "SubscribedToEmailList"}, "rootbeerreview": nil},
		SchemaDescriptions: map[SchemaFormat]string{
DDL: `beer_factory CREATE messages:
CREATE TABLE customers (
CustomerID INTEGER
First TEXT
Last TEXT
StreetAddress TEXT
City TEXT
State TEXT
ZipCode INTEGER
Email TEXT
PhoneNumber TEXT
FirstPurchaseDate DATE
SubscribedToEmailList TEXT
Gender TEXT
,
PRIMARY KEY (CustomerID)
);
CREATE TABLE geolocation (
LocationID INTEGER
Latitude REAL
Longitude REAL
,
PRIMARY KEY (LocationID)
FOREIGN KEY (LocationID) REFERENCES location (LocationID)
);
CREATE TABLE location (
LocationID INTEGER
LocationName TEXT
StreetAddress TEXT
City TEXT
State TEXT
ZipCode INTEGER
,
PRIMARY KEY (LocationID)
FOREIGN KEY (LocationID) REFERENCES geolocation (LocationID)
);
CREATE TABLE rootbeerbrand (
BrandID INTEGER
BrandName TEXT
FirstBrewedYear INTEGER
BreweryName TEXT
City TEXT
State TEXT
Country TEXT
Description TEXT
CaneSugar TEXT
CornSyrup TEXT
Honey TEXT
ArtificialSweetener TEXT
Caffeinated TEXT
Alcoholic TEXT
AvailableInCans TEXT
AvailableInBottles TEXT
AvailableInKegs TEXT
Website TEXT
FacebookPage TEXT
Twitter TEXT
WholesaleCost REAL
CurrentRetailPrice REAL
,
PRIMARY KEY (BrandID)
);
CREATE TABLE rootbeer (
RootBeerID INTEGER
BrandID INTEGER
ContainerType TEXT
LocationID INTEGER
PurchaseDate DATE
,
PRIMARY KEY (RootBeerID)
FOREIGN KEY (BrandID) REFERENCES rootbeerbrand (BrandID)
FOREIGN KEY (LocationID) REFERENCES geolocation (LocationID)
);
CREATE TABLE rootbeerreview (
CustomerID INTEGER
BrandID INTEGER
StarRating INTEGER
ReviewDate DATE
Review TEXT
,
PRIMARY KEY (BrandID)
FOREIGN KEY (BrandID) REFERENCES rootbeerbrand (BrandID)
FOREIGN KEY (CustomerID) REFERENCES customers (CustomerID)
);
CREATE TABLE transaction (
TransactionID INTEGER
CreditCardNumber INTEGER
CustomerID INTEGER
TransactionDate DATE
CreditCardType TEXT
LocationID INTEGER
RootBeerID INTEGER
PurchasePrice REAL
,
PRIMARY KEY (TransactionID)
FOREIGN KEY (RootBeerID) REFERENCES rootbeer (RootBeerID)
FOREIGN KEY (LocationID) REFERENCES location (LocationID)
FOREIGN KEY (CustomerID) REFERENCES customers (CustomerID)
);`,
			MSchema: `【DB_ID】 beer_factory
【Schema】
# Table: customers
[
(CustomerID:INTEGER, Primary Key, Examples: [101811, 103508, 104939]),
(First:TEXT, Examples: [Kenneth, Madeleine, Damen]),
(Last:TEXT, Examples: [Walton, Jones, Wheeler]),
(StreetAddress:TEXT, Examples: [6715 Commonwealth Dr, 3603 Leola Way, 6740 Branwood Way]),
(City:TEXT, Examples: [Sacramento, Orangevale, Folsom]),
(State:TEXT, Examples: [CA]),
(ZipCode:INTEGER, Examples: [94256, 94258, 95662]),
(Email:TEXT),
(PhoneNumber:TEXT, Examples: [(916) 918-1561, (916) 186-9423, (916) 164-1156]),
(FirstPurchaseDate:DATE, Examples: [2013-05-30]),
(SubscribedToEmailList:TEXT, Examples: [FALSE, TRUE]),
(Gender:TEXT, Examples: [M, F])
]
# Table: transaction
[
(TransactionID:INTEGER, Primary Key, Examples: [100000, 100001, 100002]),
(CreditCardNumber:INTEGER, Examples: [6011583832864739, 4716634257568793, 5597608517846968]),
(CustomerID:INTEGER, Examples: [864896, 610766, 207846]),
(TransactionDate:DATE, Examples: [2014-07-07]),
(CreditCardType:TEXT, Examples: [Discover, Visa, MasterCard]),
(LocationID:INTEGER, Examples: [2, 1]),
(RootBeerID:INTEGER, Examples: [105661, 105798, 102514]),
(PurchasePrice:REAL, Examples: [3.0, 1.0])
]
# Table: geolocation
[
(LocationID:INTEGER, Primary Key, Examples: [0, 1, 2]),
(Latitude:REAL, Examples: [0.0, 38.566129, 38.559615]),
(Longitude:REAL, Examples: [0.0, -121.426432, -121.42243])
]
# Table: rootbeerbrand
[
(BrandID:INTEGER, Primary Key, Examples: [10001, 10002, 10003]),
(BrandName:TEXT, Examples: [A&W, A.J. Stephans, Abita]),
(FirstBrewedYear:INTEGER, Examples: [1919, 1926, 1986]),
(BreweryName:TEXT, Examples: [Dr Pepper Snapple Group]),
(City:TEXT, Examples: [Lodi, Fall River, Covington]),
(State:TEXT, Examples: [CA, MA, LA]),
(Country:TEXT, Examples: [United States, Australia]),
(Description:TEXT),
(CaneSugar:TEXT, Examples: [FALSE, TRUE]),
(CornSyrup:TEXT, Examples: [TRUE, FALSE]),
(Honey:TEXT, Examples: [FALSE, TRUE]),
(ArtificialSweetener:TEXT, Examples: [FALSE, TRUE]),
(Caffeinated:TEXT, Examples: [FALSE, TRUE]),
(Alcoholic:TEXT, Examples: [FALSE]),
(AvailableInCans:TEXT, Examples: [TRUE, FALSE]),
(AvailableInBottles:TEXT, Examples: [FALSE, TRUE]),
(AvailableInKegs:TEXT, Examples: [FALSE, TRUE]),
(Website:TEXT),
(FacebookPage:TEXT),
(Twitter:TEXT),
(WholesaleCost:REAL, Examples: [0.42, 0.98, 1.13]),
(CurrentRetailPrice:REAL, Examples: [1.0, 3.0, 44.0])
]
# Table: rootbeer
[
(RootBeerID:INTEGER, Primary Key, Examples: [100000, 100001, 100002]),
(BrandID:INTEGER, Examples: [10001, 10002, 10003]),
(ContainerType:TEXT, Examples: [Bottle, Can]),
(LocationID:INTEGER, Examples: [1, 2]),
(PurchaseDate:DATE, Examples: [2015-07-03])
]
# Table: location
[
(LocationID:INTEGER, Primary Key, Examples: [0, 1, 2]),
(LocationName:TEXT, Examples: [LOST]),
(StreetAddress:TEXT, Examples: [6000 J St]),
(City:TEXT, Examples: [Sacramento]),
(State:TEXT, Examples: [CA]),
(ZipCode:INTEGER, Examples: [95819])
]
# Table: rootbeerreview
[
(CustomerID:INTEGER, Primary Key, Examples: [101811, 105549, 105771]),
(BrandID:INTEGER, Primary Key, Examples: [10012, 10014, 10015]),
(StarRating:INTEGER, Examples: [5, 1, 3]),
(ReviewDate:DATE, Examples: [2013-07-15]),
(Review:TEXT)
]
【Foreign keys】
transaction.CustomerID=customers.CustomerID
transaction.LocationID=location.LocationID
transaction.RootBeerID=rootbeer.RootBeerID
geolocation.LocationID=location.LocationID
rootbeer.LocationID=geolocation.LocationID
rootbeer.LocationID=location.LocationID
rootbeer.BrandID=rootbeerbrand.BrandID
location.LocationID=geolocation.LocationID
rootbeerreview.CustomerID=customers.CustomerID
rootbeerreview.BrandID=rootbeerbrand.BrandID`,
			MACSchema: `# Table: customers
[
  (CustomerID, customer id.),
  (First, first name. Value examples: ['Scott', 'Joyce', 'John', 'Bob', 'Mildred', 'Mike'].),
  (Last, last name. Value examples: ['Anderson', 'Thomas', 'Smith', 'Ryan', 'Ross', 'Oliver'].),
  (StreetAddress, street address. Value examples: ['9978 Glenleigh Ct', '9977 Twin Trails Dr', '9938 Longridge Way', '993 Lomax Ct', '9907 Dutton Way', '99 Rushden Dr'].),
  (City, City. Value examples: ['Sacramento', 'Elk Grove', 'Folsom', 'Citrus Heights', 'Rancho Cordova', 'Carmichael'].),
  (State, State. Value examples: ['CA'].),
  (ZipCode, zip code.),
  (Email, Email.),
  (PhoneNumber, phone number. Value examples: ['(916) 996-4789', '(916) 994-3095', '(916) 992-8425', '(916) 992-5021', '(916) 992-2365', '(916) 992-1299'].),
  (FirstPurchaseDate, first purchase date. Value examples: ['2012-07-03'].),
  (SubscribedToEmailList, subscribed to email list. Value examples: ['TRUE', 'FALSE'].),
  (Gender, Gender. Value examples: ['M', 'F'].)
]
# Table: geolocation
[
  (LocationID, location id.),
  (Latitude, Latitude. Value examples: [38.566129, 38.559615, 0.0].),
  (Longitude, Longitude. Value examples: [0.0, -121.42243, -121.426432].)
]
# Table: location
[
  (LocationID, location id.),
  (LocationName, location name. Value examples: ['Sac State Union', 'Sac State American River Courtyard', 'LOST'].),
  (StreetAddress, street address. Value examples: [None, '6000 J St'].),
  (City, City. Value examples: [None, 'Sacramento'].),
  (State, State. Value examples: [None, 'CA'].),
  (ZipCode, zip code. Value examples: [None, 95819].)
]
# Table: rootbeerbrand
[
  (BrandID, brand id.),
  (BrandName, brand name. Value examples: ["Virgil's", 'Thomas Kemper', 'Sprecher', "Sparky's Fresh Draft", 'River City', 'Mug'].),
  (FirstBrewedYear, first brewed year.),
  (BreweryName, brewery name. Value examples: ['Dr Pepper Snapple Group', 'Thomas Kemper Soda', "The Dad's Root Beer Company ", 'Stewarts', 'Sprecher Brewery', 'Shipyard Brewing Company'].),
  (City, City. Value examples: [None, 'Chicago', 'St. Louis', 'Portland', 'San Francisco', 'Sacramento', 'Port Angeles'].),
  (State, State. Value examples: [None, 'CA', 'IL', 'WA', 'MO', 'LA', 'WI'].),
  (Country, Country. Value examples: ['United States', 'Australia'].),
  (Description, Description.),
  (CaneSugar, cane sugar. Value examples: ['TRUE', 'FALSE'].),
  (CornSyrup, corn syrup. Value examples: ['FALSE', 'TRUE'].),
  (Honey, Honey. Value examples: ['FALSE', 'TRUE'].),
  (ArtificialSweetener, artificial sweetener. Value examples: ['FALSE', 'TRUE'].),
  (Caffeinated, Caffeinated. Value examples: ['FALSE', 'TRUE'].),
  (Alcoholic, Alcoholic. Value examples: ['FALSE'].),
  (AvailableInCans, available in cans. Value examples: ['FALSE', 'TRUE'].),
  (AvailableInBottles, available in bottles. Value examples: ['TRUE', 'FALSE'].),
  (AvailableInKegs, available in kegs. Value examples: ['FALSE', 'TRUE'].),
  (Website, Website.),
  (FacebookPage, facebook page.),
  (Twitter, Twitter.),
  (WholesaleCost, wholesale cost.),
  (CurrentRetailPrice, current retail price. Value examples: [3.0, 1.0, 44.0].)
]
# Table: rootbeer
[
  (RootBeerID, root beer id.),
  (BrandID, brandid.),
  (ContainerType, container type. Value examples: ['Bottle', 'Can'].),
  (LocationID, location id.),
  (PurchaseDate, purchase date. Value examples: ['2015-08-05'].)
]
# Table: rootbeerreview
[
  (CustomerID, customer id.),
  (BrandID, brand id.),
  (StarRating, star rating. Value examples: [4, 2, 3, 5, 1].),
  (ReviewDate, review date. Value examples: ['2013-09-18'].),
  (Review, Review.)
]
# Table: transaction
[
  (TransactionID, transaction id.),
  (CreditCardNumber, credit card number.),
  (CustomerID, customer id.),
  (TransactionDate, transaction date. Value examples: ['2015-10-01'].),
  (CreditCardType, credit card type. Value examples: ['Visa', 'MasterCard', 'Discover', 'American Express'].),
  (LocationID, location id.),
  (RootBeerID, root beer id.),
  (PurchasePrice, purchase price. Value examples: [3.0, 1.0].)
]`,
			Basic: `table 'customers' with columns: CustomerID (INTEGER), First (TEXT), Last (TEXT), StreetAddress (TEXT), City (TEXT), State (TEXT), ZipCode (INTEGER), Email (TEXT), PhoneNumber (TEXT), FirstPurchaseDate (DATE), SubscribedToEmailList (TEXT), Gender (TEXT)
table 'geolocation' with columns: LocationID (INTEGER), Latitude (REAL), Longitude (REAL)
table 'location' with columns: LocationID (INTEGER), LocationName (TEXT), StreetAddress (TEXT), City (TEXT), State (TEXT), ZipCode (INTEGER)
table 'rootbeerbrand' with columns: BrandID (INTEGER), BrandName (TEXT), FirstBrewedYear (INTEGER), BreweryName (TEXT), City (TEXT), State (TEXT), Country (TEXT), Description (TEXT), CaneSugar (TEXT), CornSyrup (TEXT), Honey (TEXT), ArtificialSweetener (TEXT), Caffeinated (TEXT), Alcoholic (TEXT), AvailableInCans (TEXT), AvailableInBottles (TEXT), AvailableInKegs (TEXT), Website (TEXT), FacebookPage (TEXT), Twitter (TEXT), WholesaleCost (REAL), CurrentRetailPrice (REAL)
table 'rootbeer' with columns: RootBeerID (INTEGER), BrandID (INTEGER), ContainerType (TEXT), LocationID (INTEGER), PurchaseDate (DATE)
table 'rootbeerreview' with columns: CustomerID (INTEGER), BrandID (INTEGER), StarRating (INTEGER), ReviewDate (DATE), Review (TEXT)
table 'transaction' with columns: TransactionID (INTEGER), CreditCardNumber (INTEGER), CustomerID (INTEGER), TransactionDate (DATE), CreditCardType (TEXT), LocationID (INTEGER), RootBeerID (INTEGER), PurchasePrice (REAL)
Relations:
geolocation.LocationID -> location.LocationID
location.LocationID -> geolocation.LocationID
rootbeer.BrandID -> rootbeerbrand.BrandID
rootbeer.LocationID -> geolocation.LocationID
rootbeerreview.BrandID -> rootbeerbrand.BrandID
rootbeerreview.CustomerID -> customers.CustomerID
transaction.RootBeerID -> rootbeer.RootBeerID
transaction.LocationID -> location.LocationID
transaction.CustomerID -> customers.CustomerID`,
		},
	},
	{
		DBID: "chicago_crime",
		Question: "Provide at least 5 ward office addresses associated with the crimes that happened in the community of Montclare.",
		Evidence: "\"Montclare\" is the community_area_name",
		Expected:  map[string][]string{"Crime": {"community_area_no", "ward_no"}, "Community_Area": nil, "Ward": {"ward_office_address", "ward_no"}},
		SchemaDescriptions: map[SchemaFormat]string{
DDL: `chicago_crime CREATE messages:
CREATE TABLE Community_Area (
community_area_no INTEGER
community_area_name TEXT
side TEXT
population TEXT
,
PRIMARY KEY (community_area_no)
);
CREATE TABLE District (
district_no INTEGER
district_name TEXT
address TEXT
zip_code INTEGER
commander TEXT
email TEXT
phone TEXT
fax TEXT
tty TEXT
twitter TEXT
,
PRIMARY KEY (district_no)
);
CREATE TABLE FBI_Code (
fbi_code_no TEXT
title TEXT
description TEXT
crime_against TEXT
,
PRIMARY KEY (fbi_code_no)
);
CREATE TABLE IUCR (
iucr_no TEXT
primary_description TEXT
secondary_description TEXT
index_code TEXT
,
PRIMARY KEY (iucr_no)
);
CREATE TABLE Neighborhood (
neighborhood_name TEXT
community_area_no INTEGER
,
PRIMARY KEY (neighborhood_name)
FOREIGN KEY (community_area_no) REFERENCES Community_Area (community_area_no)
);
CREATE TABLE Ward (
ward_no INTEGER
alderman_first_name TEXT
alderman_last_name TEXT
alderman_name_suffix TEXT
ward_office_address TEXT
ward_office_zip TEXT
ward_email TEXT
ward_office_phone TEXT
ward_office_fax TEXT
city_hall_office_room INTEGER
city_hall_office_phone TEXT
city_hall_office_fax TEXT
Population INTEGER
,
PRIMARY KEY (ward_no)
);
CREATE TABLE Crime (
report_no INTEGER
case_number TEXT
date TEXT
block TEXT
iucr_no TEXT
location_description TEXT
arrest TEXT
domestic TEXT
beat INTEGER
district_no INTEGER
ward_no INTEGER
community_area_no INTEGER
fbi_code_no TEXT
latitude TEXT
longitude TEXT
,
PRIMARY KEY (report_no)
FOREIGN KEY (fbi_code_no) REFERENCES FBI_Code (fbi_code_no)
FOREIGN KEY (community_area_no) REFERENCES Community_Area (community_area_no)
FOREIGN KEY (district_no) REFERENCES District (district_no)
FOREIGN KEY (iucr_no) REFERENCES IUCR (iucr_no)
FOREIGN KEY (ward_no) REFERENCES Ward (ward_no)
);`,
			MSchema: `【DB_ID】 chicago_crime
【Schema】
# Table: IUCR
[
(iucr_no:TEXT, Primary Key, Examples: [031A, 033A]),
(primary_description:TEXT, Examples: [HOMICIDE, CRIM SEXUAL ASSAULT, BATTERY]),
(secondary_description:TEXT, Examples: [FIRST DEGREE MURDER]),
(index_code:TEXT, Examples: [I, N])
]
# Table: Neighborhood
[
(neighborhood_name:TEXT, Primary Key, Examples: [Albany Park, Altgeld Gardens, Andersonville]),
(community_area_no:INTEGER, Examples: [14, 54, 77])
]
# Table: Community_Area
[
(community_area_no:INTEGER, Primary Key, Examples: [1, 2, 3]),
(community_area_name:TEXT, Examples: [Rogers Park, West Ridge, Uptown]),
(side:TEXT, Examples: [Far North , North , Central]),
(population:TEXT, Examples: [54,991, 71,942, 56,362])
]
# Table: District
[
(district_no:INTEGER, Primary Key, Examples: [1, 2, 3]),
(district_name:TEXT, Examples: [Central, Wentworth, Grand Crossing]),
(address:TEXT, Examples: [1718 South State Street]),
(zip_code:INTEGER, Examples: [60616, 60609, 60637]),
(commander:TEXT, Examples: [Jake M. Alderden, Joshua Wallace, Eve T. Quarterman]),
(email:TEXT, Examples: [CAPS001District@chicagopolice.org]),
(phone:TEXT, Examples: [312-745-4290, 312-747-8366, 312-747-8201]),
(fax:TEXT, Examples: [312-745-3694, 312-747-5396, 312-747-5479]),
(tty:TEXT, Examples: [312-745-3693, 312-747-6656, 312-747-9168]),
(twitter:TEXT, Examples: [ChicagoCAPS01, ChicagoCAPS02, ChicagoCAPS03])
]
# Table: Crime
[
(report_no:INTEGER, Primary Key, Examples: [23757, 23758, 23759]),
(case_number:TEXT, Examples: [JB100159, JB100522, JB100839]),
(date:TEXT, Examples: [1/1/2018 2:46, 1/1/2018 11:33, 1/1/2018 18:27]),
(block:TEXT, Examples: [039XX W CORNELIA AVE]),
(iucr_no:TEXT, Examples: [110, 143B, 1310]),
(location_description:TEXT, Examples: [AUTO, APARTMENT, ALLEY]),
(arrest:TEXT, Examples: [FALSE, TRUE]),
(domestic:TEXT, Examples: [FALSE, TRUE]),
(beat:INTEGER, Examples: [1732, 1935, 935]),
(district_no:INTEGER, Examples: [17, 19, 9]),
(ward_no:INTEGER, Examples: [30, 43, 3]),
(community_area_no:INTEGER, Examples: [21, 7, 37]),
(fbi_code_no:TEXT, Examples: [01A, 15, 14]),
(latitude:TEXT, Examples: [41.94456125, 41.92972657, 41.808168]),
(longitude:TEXT, Examples: [-87.72668181, -87.64092074, -87.63333646])
]
# Table: Ward
[
(ward_no:INTEGER, Primary Key, Examples: [1, 2, 3]),
(alderman_first_name:TEXT, Examples: [Daniel, Brian, Pat]),
(alderman_last_name:TEXT, Examples: [La Spata, Hopkins, Dowell]),
(alderman_name_suffix:TEXT, Examples: [Jr.]),
(ward_office_address:TEXT, Examples: [1958 N. Milwaukee Ave.]),
(ward_office_zip:TEXT, Examples: [60647, 60622, 60609]),
(ward_email:TEXT),
(ward_office_phone:TEXT, Examples: [872.206.2685, 312.643.2299, 773.373.9273]),
(ward_office_fax:TEXT, Examples: [312.448.8829, 773.536.7296, 773.324.1585]),
(city_hall_office_room:INTEGER, Examples: [200, 305, 300]),
(city_hall_office_phone:TEXT, Examples: [312.744.6836, 312.744.8734, 312.744.2690]),
(city_hall_office_fax:TEXT, Examples: [312.744.6712, 312.744.7738, 312.744.3195]),
(Population:INTEGER, Examples: [56149, 55805, 53039])
]
# Table: FBI_Code
[
(fbi_code_no:TEXT, Primary Key, Examples: [01A, 01B, 04A]),
(title:TEXT, Examples: [Homicide 1st & 2nd Degree]),
(description:TEXT),
(crime_against:TEXT, Examples: [Persons, Property, Society])
]
【Foreign keys】
Neighborhood.community_area_no=Community_Area.community_area_no
Crime.ward_no=Ward.ward_no
Crime.iucr_no=IUCR.iucr_no
Crime.district_no=District.district_no
Crime.community_area_no=Community_Area.community_area_no
Crime.fbi_code_no=FBI_Code.fbi_code_no`,
			MACSchema: `# Table: Community_Area
[
  (community_area_no, community area number.),
  (community_area_name, community area name. Value examples: ['Woodlawn', 'West Town', 'West Ridge', 'West Pullman', 'West Lawn', 'West Garfield Park'].),
  (side, side. Value examples: ['Southwest ', 'South ', 'Far Southeast ', 'Far North ', 'West ', 'Northwest '].),
  (population, population. Value examples: ['98,514', '94,368', '9,426', '81,432', '80,484', '79,288'].)
]
# Table: District
[
  (district_no, district number.),
  (district_name, district name. Value examples: ['Wentworth', 'Town Hall', 'South Chicago', 'Shakespeare', 'Rogers Park', 'Ogden'].),
  (address, address. Value examples: ['850 West Addison St.', '7808 South Halsted Street', '727 East 111th St', '7040 S Cottage Grove Ave', '6464 N Clark St', '5701 W Madison Ave'].),
  (zip_code, zip code.),
  (commander, commander. Value examples: ['Yolanda Talley', 'Stephen C. Chung', 'Sean Joyce', 'Ronald A. Pontecore Jr.', 'Robert A. Rubio', 'Rahman S. Muhammad'].),
  (email, email.),
  (phone, phone. Value examples: ['312-747-8730', '312-747-8366', '312-747-8227', '312-747-8220', '312-747-8210', '312-747-8205'].),
  (fax, fax. Value examples: ['312-747-8545', '312-747-7429', '312-747-6558', '312-747-5935', '312-747-5479', '312-747-5396'].),
  (tty, tty. Value examples: [None, '312-747-9172', '312-747-9169', '312-747-9168', '312-747-8116', '312-747-7471'].),
  (twitter, twitter. Value examples: [ChicagoCAPS25, ChicagoCAPS24, ChicagoCAPS22, ChicagoCAPS20, ChicagoCAPS19, ChicagoCAPS18].)
]
# Table: FBI_Code
[
  (fbi_code_no, fbi code number.),
  (title, title. Value examples: ['Weapons Violation', 'Vandalism', 'Stolen Property', 'Simple Battery', 'Simple Assault', 'Robbery'].),
  (description, description.),
  (crime_against, crime against. Value examples: ['Property', 'Society', 'Persons', 'Persons and Society'].)
]
# Table: IUCR
[
  (iucr_no, iucr number.),
  (primary_description, primary description. Value examples: ['NARCOTICS', 'OTHER OFFENSE', 'DECEPTIVE PRACTICE', 'GAMBLING', 'BATTERY', 'WEAPONS VIOLATION'].),
  (secondary_description, secondary description.),
  (index_code, index code. Value examples: ['N', 'I'].)
]
# Table: Neighborhood
[
  (neighborhood_name, neighborhood name.),
  (community_area_no, community area number.)
]
# Table: Ward
[
  (ward_no, ward no.),
  (alderman_first_name, alderman first name. Value examples: ['Michael', 'Matthew', 'James', 'Anthony', 'Walter', 'Thomas'].),
  (alderman_last_name, alderman last name. Value examples: ['Lopez', 'Waguespack', 'Villegas', 'Vasquez', 'Tunney', 'Thompson'].),
  (alderman_name_suffix, alderman name suffix. Value examples: [None, 'Jr.'].),
  (ward_office_address, ward office address. Value examples: [None, '9011 S. Ashland, Unit B', '8539 S. Cottage Grove Ave.', '8359 S. Pulaski Rd.', '7442 N Harlem Ave.', '700 E. 79th Street'].),
  (ward_office_zip, ward office zip. Value examples: [None, '60618', '60609', '60659', '60640', '60639', '60630'].),
  (ward_email, ward email.),
  (ward_office_phone, ward office phone. Value examples: [None, '773.762.1771', '872.206.2685', '773.966.5336', '773.928.6961', '773.887.3772', '773.881.9300'].),
  (ward_office_fax, ward office fax. Value examples: [None, '773.762.1825', '872-206-6826', '773.881.9383', '773.794.8576', '773.672.5133', '773.582.3332'].),
  (city_hall_office_room, city hall office room. Value examples: [300, 200, 305, 302].),
  (city_hall_office_phone, city hall office phone. Value examples: [None, '312.744.6858', '312.744.8734', '312.744.6868', '312.744.6857', '312.744.6856'].),
  (city_hall_office_fax, city hall office fax. Value examples: [None, '312.744.9182', '312.744.8457', '312.744.7738', '312.744.6860', '312.744.6849', '312.744.6825'].),
  (Population, Population.)
]
# Table: Crime
[
  (report_no, report number.),
  (case_number, case number. Value examples: ['JB522024', 'JB458747', 'JB560410', 'JB523961', 'JB485287', 'JB483810'].),
  (date, date. Value examples: ['1/1/2018 0:01', '1/1/2018 0:00', '1/1/2018 12:00', '5/1/2018 12:00', '6/1/2018 12:00', '7/1/2018 0:00'].),
  (block, block. Value examples: ['001XX N STATE ST', '0000X N STATE ST', '008XX N MICHIGAN AVE', '0000X N TERMINAL ST', '0000X S STATE ST', '011XX S CANAL ST'].),
  (iucr_no, Illinois Uniform Crime Reporting number.),
  (location_description, location description.),
  (arrest, arrest. Value examples: ['FALSE', 'TRUE'].),
  (domestic, domestic. Value examples: ['FALSE', 'TRUE'].),
  (beat, beat.),
  (district_no, district number.),
  (ward_no, ward number.),
  (community_area_no, community area number.),
  (fbi_code_no, fbi code number.),
  (latitude, latitude. Value examples: [None, '41.88350019', '41.97629041', '41.89789513', '41.86854191', '41.88239406', '41.90966425'].),
  (longitude, longitude. Value examples: [None, '-87.6278767', '-87.90522722', '-87.62409661', '-87.63923536', '-87.6278448', '-87.74272882'].)
]`,
			Basic: `table 'Community_Area' with columns: community_area_no (INTEGER), community_area_name (TEXT), side (TEXT), population (TEXT)
table 'District' with columns: district_no (INTEGER), district_name (TEXT), address (TEXT), zip_code (INTEGER), commander (TEXT), email (TEXT), phone (TEXT), fax (TEXT), tty (TEXT), twitter (TEXT)
table 'FBI_Code' with columns: fbi_code_no (TEXT), title (TEXT), description (TEXT), crime_against (TEXT)
table 'IUCR' with columns: iucr_no (TEXT), primary_description (TEXT), secondary_description (TEXT), index_code (TEXT)
table 'Neighborhood' with columns: neighborhood_name (TEXT), community_area_no (INTEGER)
table 'Ward' with columns: ward_no (INTEGER), alderman_first_name (TEXT), alderman_last_name (TEXT), alderman_name_suffix (TEXT), ward_office_address (TEXT), ward_office_zip (TEXT), ward_email (TEXT), ward_office_phone (TEXT), ward_office_fax (TEXT), city_hall_office_room (INTEGER), city_hall_office_phone (TEXT), city_hall_office_fax (TEXT), Population (INTEGER)
table 'Crime' with columns: report_no (INTEGER), case_number (TEXT), date (TEXT), block (TEXT), iucr_no (TEXT), location_description (TEXT), arrest (TEXT), domestic (TEXT), beat (INTEGER), district_no (INTEGER), ward_no (INTEGER), community_area_no (INTEGER), fbi_code_no (TEXT), latitude (TEXT), longitude (TEXT)
Relations:
Neighborhood.community_area_no -> Community_Area.community_area_no
Crime.fbi_code_no -> FBI_Code.fbi_code_no
Crime.community_area_no -> Community_Area.community_area_no
Crime.district_no -> District.district_no
Crime.iucr_no -> IUCR.iucr_no
Crime.ward_no -> Ward.ward_no`,
		},
	},
	{
		DBID: "books",
		Question: "Which country does the customer with the email \"rturbitt2@geocities.jp\" from?",
		Evidence: "\"rturbitt2@geocities.jp\" is the email of customer; country refers to country_name",
		Expected:  map[string][]string{"country": nil, "address": nil, "customer": nil, "customer_address": nil},
		SchemaDescriptions: map[SchemaFormat]string{
DDL: `books CREATE messages:
CREATE TABLE address_status (
status_id INTEGER
address_status TEXT
,
PRIMARY KEY (status_id)
);
CREATE TABLE author (
author_id INTEGER
author_name TEXT
,
PRIMARY KEY (author_id)
);
CREATE TABLE book_language (
language_id INTEGER
language_code TEXT
language_name TEXT
,
PRIMARY KEY (language_id)
);
CREATE TABLE country (
country_id INTEGER
country_name TEXT
,
PRIMARY KEY (country_id)
);
CREATE TABLE address (
address_id INTEGER
street_number TEXT
street_name TEXT
city TEXT
country_id INTEGER
,
PRIMARY KEY (address_id)
FOREIGN KEY (country_id) REFERENCES country (country_id)
);
CREATE TABLE customer (
customer_id INTEGER
first_name TEXT
last_name TEXT
email TEXT
,
PRIMARY KEY (customer_id)
);
CREATE TABLE customer_address (
customer_id INTEGER
address_id INTEGER
status_id INTEGER
,
PRIMARY KEY (address_id)
FOREIGN KEY (customer_id) REFERENCES customer (customer_id)
FOREIGN KEY (address_id) REFERENCES address (address_id)
);
CREATE TABLE order_status (
status_id INTEGER
status_value TEXT
,
PRIMARY KEY (status_id)
);
CREATE TABLE publisher (
publisher_id INTEGER
publisher_name TEXT
,
PRIMARY KEY (publisher_id)
);
CREATE TABLE book (
book_id INTEGER
title TEXT
isbn13 TEXT
language_id INTEGER
num_pages INTEGER
publication_date DATE
publisher_id INTEGER
,
PRIMARY KEY (book_id)
FOREIGN KEY (publisher_id) REFERENCES publisher (publisher_id)
FOREIGN KEY (language_id) REFERENCES book_language (language_id)
);
CREATE TABLE book_author (
book_id INTEGER
author_id INTEGER
,
PRIMARY KEY (author_id)
FOREIGN KEY (book_id) REFERENCES book (book_id)
FOREIGN KEY (author_id) REFERENCES author (author_id)
);
CREATE TABLE shipping_method (
method_id INTEGER
method_name TEXT
cost REAL
,
PRIMARY KEY (method_id)
);
CREATE TABLE cust_order (
order_id INTEGER
order_date DATETIME
customer_id INTEGER
shipping_method_id INTEGER
dest_address_id INTEGER
,
PRIMARY KEY (order_id)
FOREIGN KEY (customer_id) REFERENCES customer (customer_id)
);
CREATE TABLE order_history (
history_id INTEGER
order_id INTEGER
status_id INTEGER
status_date DATETIME
,
PRIMARY KEY (history_id)
FOREIGN KEY (order_id) REFERENCES cust_order (order_id)
FOREIGN KEY (status_id) REFERENCES order_status (status_id)
);
CREATE TABLE order_line (
line_id INTEGER
order_id INTEGER
book_id INTEGER
price REAL
,
PRIMARY KEY (line_id)
FOREIGN KEY (order_id) REFERENCES cust_order (order_id)
FOREIGN KEY (book_id) REFERENCES book (book_id)
);`,
			MSchema: `【DB_ID】 books
【Schema】
# Table: publisher
[
(publisher_id:INTEGER, Primary Key, Examples: [1, 2, 3]),
(publisher_name:TEXT, Examples: [10/18, 1st Book Library, 1st World Library])
]
# Table: customer_address
[
(customer_id:INTEGER, Primary Key, Examples: [1, 2, 3]),
(address_id:INTEGER, Primary Key, Examples: [606, 266, 376]),
(status_id:INTEGER, Examples: [1, 2])
]
# Table: shipping_method
[
(method_id:INTEGER, Primary Key, Examples: [1, 2, 3]),
(method_name:TEXT, Examples: [Standard, Priority, Express]),
(cost:REAL, Examples: [5.9, 8.9, 11.9])
]
# Table: book_author
[
(book_id:INTEGER, Primary Key, Examples: [1, 2, 3]),
(author_id:INTEGER, Primary Key, Examples: [1, 2, 3])
]
# Table: book_language
[
(language_id:INTEGER, Primary Key, Examples: [1, 2, 3]),
(language_code:TEXT, Examples: [eng, en-US, fre]),
(language_name:TEXT, Examples: [English])
]
# Table: customer
[
(customer_id:INTEGER, Primary Key, Examples: [1, 2, 3]),
(first_name:TEXT, Examples: [Ursola, Ruthanne, Reidar]),
(last_name:TEXT, Examples: [Purdy, Vatini, Turbitt]),
(email:TEXT)
]
# Table: order_status
[
(status_id:INTEGER, Primary Key, Examples: [1, 2, 3]),
(status_value:TEXT, Examples: [Order Received, Pending Delivery, Delivery In Progress])
]
# Table: address
[
(address_id:INTEGER, Primary Key, Examples: [1, 2, 3]),
(street_number:TEXT, Examples: [57, 86, 292]),
(street_name:TEXT, Examples: [Glacier Hill Avenue, Dottie Junction, Ramsey Avenue]),
(city:TEXT, Examples: [Torbat-e Jām, Beaumont, Cayambe]),
(country_id:INTEGER, Examples: [95, 37, 60])
]
# Table: address_status
[
(status_id:INTEGER, Primary Key, Examples: [1, 2]),
(address_status:TEXT, Examples: [Active, Inactive])
]
# Table: author
[
(author_id:INTEGER, Primary Key, Examples: [1, 2, 3]),
(author_name:TEXT, Examples: [A. Bartlett Giamatti, A. Elizabeth Delany, A. Merritt])
]
# Table: order_line
[
(line_id:INTEGER, Primary Key, Examples: [1024, 1025, 1026]),
(order_id:INTEGER, Examples: [2051, 899, 4994]),
(book_id:INTEGER, Examples: [10720, 10105, 6503]),
(price:REAL, Examples: [3.19, 1.24, 14.74])
]
# Table: order_history
[
(history_id:INTEGER, Primary Key, Examples: [1, 2, 3]),
(order_id:INTEGER, Examples: [1, 2, 3]),
(status_id:INTEGER, Examples: [1, 2, 3]),
(status_date:DATETIME, Examples: [2021-07-14 17:04:28])
]
# Table: cust_order
[
(order_id:INTEGER, Primary Key, Examples: [1, 2, 3]),
(order_date:DATETIME, Examples: [2021-07-14 10:47:19]),
(customer_id:INTEGER, Examples: [387, 1256, 1335]),
(shipping_method_id:INTEGER, Examples: [4, 2, 1]),
(dest_address_id:INTEGER, Examples: [1, 2, 3])
]
# Table: country
[
(country_id:INTEGER, Primary Key, Examples: [1, 2, 3]),
(country_name:TEXT, Examples: [Afghanistan, Netherlands Antilles, Albania])
]
# Table: book
[
(book_id:INTEGER, Primary Key, Examples: [1, 2, 3]),
(title:TEXT, Examples: [The World's First Love: Mary Mother of God]),
(isbn13:TEXT, Examples: [8987059752, 20049130001, 23755004321]),
(language_id:INTEGER, Examples: [2, 1, 5]),
(num_pages:INTEGER, Examples: [276, 352, 128]),
(publication_date:DATE, Examples: [1996-09-01]),
(publisher_id:INTEGER, Examples: [1010, 1967, 1978])
]
【Foreign keys】
customer_address.address_id=address.address_id
customer_address.customer_id=customer.customer_id
book_author.author_id=author.author_id
book_author.book_id=book.book_id
address.country_id=country.country_id
order_line.book_id=book.book_id
order_line.order_id=cust_order.order_id
order_history.status_id=order_status.status_id
order_history.order_id=cust_order.order_id
cust_order.customer_id=customer.customer_id
book.language_id=book_language.language_id
book.publisher_id=publisher.publisher_id`,
			MACSchema: `# Table: address_status
[
  (status_id, status id.),
  (address_status, address status. Value examples: ['Inactive', 'Active'].)
]
# Table: author
[
  (author_id, author id.),
  (author_name, author name.)
]
# Table: book_language
[
  (language_id, language id.),
  (language_code, language code. Value examples: ['zho', 'wel', 'tur', 'swe', 'srp', 'spa'].),
  (language_name, language name. Value examples: ['Welsh', 'United States English', 'Turkish', 'Swedish', 'Spanish', 'Serbian'].)
]
# Table: country
[
  (country_id, country id.),
  (country_name, country name. Value examples: ['Singapore', 'Zimbabwe (Rhodesia)', 'Zimbabwe', 'Zambia', 'Yugoslavia', 'Yemen'].)
]
# Table: address
[
  (address_id, address id.),
  (street_number, street number. Value examples: ['5', '1', '4', '0', '9', '2'].),
  (street_name, street name. Value examples: ['Glacier Hill Avenue', 'Dottie Junction', 'Ramsey Avenue'].),
  (city, city. Value examples: ['Västerås', 'Dallas', 'Chengguan', 'Xinhua', 'Villeneuve-la-Garenne', 'Tijão'].),
  (country_id, country id.)
]
# Table: customer
[
  (customer_id, customer id.),
  (first_name, first name. Value examples: ['Ardeen', 'Winifield', 'Whitney', 'Robinson', 'Natka', 'Lynette'].),
  (last_name, last name. Value examples: ['Adamec', 'Toombes', 'Theurer', 'Syers', 'Spohrmann', 'Spadari'].),
  (email, email.)
]
# Table: customer_address
[
  (customer_id, customer id.),
  (address_id, address id.),
  (status_id, status id.)
]
# Table: order_status
[
  (status_id, status id.),
  (status_value, status value. Value examples: ['Returned', 'Pending Delivery', 'Order Received', 'Delivery In Progress', 'Delivered', 'Cancelled'].)
]
# Table: publisher
[
  (publisher_id, publisher id.),
  (publisher_name, publisher name.)
]
# Table: book
[
  (book_id, book id.),
  (title, title.),
  (isbn13, isbn13. Value examples: ['9790007672386', '9789998691568', '9789879397503', '9789875801448', '9789875661707', '9789872249755'].),
  (language_id, language id.),
  (num_pages, number pages.),
  (publication_date, publication date. Value examples: ['2005-10-01'].),
  (publisher_id, publisher id.)
]
# Table: book_author
[
  (book_id, book id.),
  (author_id, author id.)
]
# Table: shipping_method
[
  (method_id, method id.),
  (method_name, method name. Value examples: ['Standard', 'Priority', 'International', 'Express'].),
  (cost, cost. Value examples: [24.5, 11.9, 8.9, 5.9].)
]
# Table: cust_order
[
  (order_id, order id.),
  (order_date, order date. Value examples: ['2022-10-02 09:42:39'].),
  (customer_id, customer id.),
  (shipping_method_id, shipping method id.),
  (dest_address_id, destination address id.)
]
# Table: order_history
[
  (history_id, history id.),
  (order_id, order id.),
  (status_id, status id.),
  (status_date, status date. Value examples: ['2022-10-26 12:31:51'].)
]
# Table: order_line
[
  (line_id, line id.),
  (order_id, order id.),
  (book_id, book id.),
  (price, price.)`,
			Basic: `table 'country' with columns: country_id (INTEGER), country_name (TEXT)
table 'address' with columns: address_id (INTEGER), street_number (TEXT), street_name (TEXT), city (TEXT), country_id (INTEGER)
table 'customer' with columns: customer_id (INTEGER), first_name (TEXT), last_name (TEXT), email (TEXT)
table 'customer_address' with columns: customer_id (INTEGER), address_id (INTEGER), status_id (INTEGER)
table 'order_status' with columns: status_id (INTEGER), status_value (TEXT)
table 'publisher' with columns: publisher_id (INTEGER), publisher_name (TEXT)
table 'book' with columns: book_id (INTEGER), title (TEXT), isbn13 (TEXT), language_id (INTEGER), num_pages (INTEGER), publication_date (DATE), publisher_id (INTEGER)
table 'book_author' with columns: book_id (INTEGER), author_id (INTEGER)
table 'shipping_method' with columns: method_id (INTEGER), method_name (TEXT), cost (REAL)
table 'cust_order' with columns: order_id (INTEGER), order_date (DATETIME), customer_id (INTEGER), shipping_method_id (INTEGER), dest_address_id (INTEGER)
table 'order_history' with columns: history_id (INTEGER), order_id (INTEGER), status_id (INTEGER), status_date (DATETIME)
table 'order_line' with columns: line_id (INTEGER), order_id (INTEGER), book_id (INTEGER), price (REAL)
Relations:
address.country_id -> country.country_id
customer_address.customer_id -> customer.customer_id
customer_address.address_id -> address.address_id
book.publisher_id -> publisher.publisher_id
book.language_id -> book_language.language_id
book_author.book_id -> book.book_id
book_author.author_id -> author.author_id
order_history.order_id -> cust_order.order_id
order_history.status_id -> order_status.status_id
order_line.book_id -> book.book_id
order_line.order_id -> cust_order.order_id
cust_order.customer_id -> customer.customer_id`,
		},
	},
}

// SchemaLinkingExample is a few-shot demonstration for schema linking.
type SchemaLinkingExample struct {
	Description string
	Question    string
	Evidence    string
	Expected    map[string][]string
}

// MSchemaExamples are few-shot examples for schema linking when using M-Schema format.
// These match the M-Schema representation (【DB_ID】, 【Schema】, 【Foreign keys】).
var MSchemaExamples = []FewShotExample{
	{
		Question: "How many users registered in January 2024?",
		SchemaText: `【DB_ID】 toy_db
【Schema】
# Table: users
[
(user_id:INTEGER, Primary Key),
(name:TEXT),
(email:TEXT),
(created_at:DATE)
]
# Table: orders
[
(order_id:INTEGER, Primary Key),
(user_id:INTEGER),
(product_id:INTEGER),
(quantity:INTEGER)
]
# Table: products
[
(product_id:INTEGER, Primary Key),
(name:TEXT),
(price:DECIMAL)
]
【Foreign keys】
orders.user_id=users.user_id`,
		Expected: map[string][]string{"users": {"user_id", "created_at"}},
	},
	{
		Question: "Find the top 5 customers by total order amount.",
		SchemaText: `【DB_ID】 toy_db
【Schema】
# Table: customers
[
(customer_id:INTEGER, Primary Key),
(name:TEXT),
(email:TEXT)
]
# Table: orders
[
(order_id:INTEGER, Primary Key),
(customer_id:INTEGER),
(total:DECIMAL),
(status:TEXT)
]
# Table: order_items
[
(item_id:INTEGER, Primary Key),
(order_id:INTEGER),
(product_id:INTEGER),
(quantity:INTEGER)
]
【Foreign keys】
orders.customer_id=customers.customer_id
order_items.order_id=orders.order_id`,
		Expected: map[string][]string{
			"customers": {"customer_id", "name"},
			"orders":   {"customer_id", "total"},
		},
	},
	{
		Question: "What is the average salary by department?",
		SchemaText: `【DB_ID】 toy_db
【Schema】
# Table: employees
[
(emp_id:INTEGER, Primary Key),
(name:TEXT),
(department_id:INTEGER),
(salary:DECIMAL)
]
# Table: departments
[
(dept_id:INTEGER, Primary Key),
(name:TEXT),
(location:TEXT)
]
【Foreign keys】
employees.department_id=departments.dept_id`,
		Expected: map[string][]string{
			"employees":   {"department_id", "salary"},
			"departments": {"dept_id", "name"},
		},
	},
}

// MACSchemaExamples are few-shot examples for schema linking when using MAC-Schema format.
// These match the MAC-Schema representation (table name + column name/description pairs).
var MACSchemaExamples = []FewShotExample{
	{
		Question: "How many users registered in January 2024?",
		SchemaText: `# Table: users
[
(user_id, user id.),
(name, full name of user.),
(email, email address.),
(created_at, account creation date.)
]
# Table: orders
[
(order_id, order id.),
(user_id, user who placed the order.),
(product_id, product ordered.),
(quantity, number of items.)
]
# Table: products
[
(product_id, product id.),
(name, product name.),
(price, product price.)
]`,
		Expected: map[string][]string{"users": {"user_id", "created_at"}},
	},
	{
		Question: "Find the top 5 customers by total order amount.",
		SchemaText: `# Table: customers
[
(customer_id, customer id.),
(name, customer name.),
(email, email address.)
]
# Table: orders
[
(order_id, order id.),
(customer_id, customer who placed the order.),
(total, total order amount.),
(status, order status.)
]
# Table: order_items
[
(item_id, order item id.),
(order_id, order id.),
(product_id, product id.),
(quantity, quantity ordered.)
]`,
		Expected: map[string][]string{
			"customers": {"customer_id", "name"},
			"orders":   {"customer_id", "total"},
		},
	},
	{
		Question: "What is the average salary by department?",
		SchemaText: `# Table: employees
[
(emp_id, employee id.),
(name, employee name.),
(department_id, department id.),
(salary, employee salary.)
]
# Table: departments
[
(dept_id, department id.),
(name, department name.),
(location, department location.)
]`,
		Expected: map[string][]string{
			"employees":   {"department_id", "salary"},
			"departments": {"dept_id", "name"},
		},
	},
}

// DDLExamples are few-shot examples for schema linking when using DDL format.
// These match the DDL representation (CREATE TABLE statements).
var DDLExamples = []FewShotExample{
	{
		Question: "How many users registered in January 2024?",
		SchemaText: `toy_db CREATE messages:
CREATE TABLE users (
user_id INTEGER
name TEXT
email TEXT
created_at DATE
,
PRIMARY KEY (user_id)
);
CREATE TABLE orders (
order_id INTEGER
user_id INTEGER
product_id INTEGER
quantity INTEGER
,
PRIMARY KEY (order_id)
FOREIGN KEY (user_id) REFERENCES users (user_id)
);
CREATE TABLE products (
product_id INTEGER
name TEXT
price DECIMAL
,
PRIMARY KEY (product_id)
);`,
		Expected: map[string][]string{"users": {"user_id", "created_at"}},
	},
	{
		Question: "Find the top 5 customers by total order amount.",
		SchemaText: `toy_db CREATE messages:
CREATE TABLE customers (
customer_id INTEGER
name TEXT
email TEXT
,
PRIMARY KEY (customer_id)
);
CREATE TABLE orders (
order_id INTEGER
customer_id INTEGER
total DECIMAL
status TEXT
,
PRIMARY KEY (order_id)
FOREIGN KEY (customer_id) REFERENCES customers (customer_id)
);
CREATE TABLE order_items (
item_id INTEGER
order_id INTEGER
product_id INTEGER
quantity INTEGER
,
PRIMARY KEY (item_id)
FOREIGN KEY (order_id) REFERENCES orders (order_id)
);`,
		Expected: map[string][]string{
			"customers": {"customer_id", "name"},
			"orders":   {"customer_id", "total"},
		},
	},
	{
		Question: "What is the average salary by department?",
		SchemaText: `toy_db CREATE messages:
CREATE TABLE employees (
emp_id INTEGER
name TEXT
department_id INTEGER
salary DECIMAL
,
PRIMARY KEY (emp_id)
);
CREATE TABLE departments (
dept_id INTEGER
name TEXT
location TEXT
,
PRIMARY KEY (dept_id)
);`,
		Expected: map[string][]string{
			"employees":   {"department_id", "salary"},
			"departments": {"dept_id", "name"},
		},
	},
}

// GetSchemaLinkExamplesForFormat returns 3 real BIRD training examples for the given format.
// Each example includes the schema description rendered in the requested format,
// matching the Python reference's SchemaLinkingFewShotFormatter behavior.
func GetSchemaLinkExamplesForFormat(format SchemaFormat) []FewShotExample {
	examples := make([]FewShotExample, len(BIRDSchemaLinkExamples))
	for i, ex := range BIRDSchemaLinkExamples {
		// Pick the best available schema description for this format.
		// Order: exact match > MSchema > MACSchema > Basic > DDL.
		schemaText, _ := getSchemaDescriptionForFormat(ex, format)
		examples[i] = FewShotExample{
			Question:   ex.Question,
			SchemaText:  schemaText,
			Evidence:    ex.Evidence,
			Expected:    ex.Expected,
		}
	}
	return examples
}

// getSchemaDescriptionForFormat returns the best schema description for the given format.
// Mirrors the Python reference's SchemaLinkingFewShotFormatter behavior: prefer an exact key
// match; otherwise fall back to the lowest-numbered (i.e. most general) available key.
func getSchemaDescriptionForFormat(ex BirdSchemaLinkExample, format SchemaFormat) (string, bool) {
	if desc, ok := ex.SchemaDescriptions[format]; ok && desc != "" {
		return desc, true
	}
	// No exact match — pick the lowest-numbered available format with non-empty content.
	var best SchemaFormat
	bestSet := false
	for k, desc := range ex.SchemaDescriptions {
		if desc == "" {
			continue
		}
		if !bestSet || k < best {
			best = k
			bestSet = true
		}
	}
	if !bestSet {
		return "", false
	}
	return ex.SchemaDescriptions[best], false
}

// GetSchemaLinkExamples returns few-shot examples matching the given schema format.
// Uses real BIRD training examples, following the Python reference's approach
// of selecting format-appropriate schema descriptions.
func GetSchemaLinkExamples(format representation.Format) []FewShotExample {
	return GetSchemaLinkExamplesForFormat(SchemaFormat(format))
}

// DefaultFewShotExamples are 3 hand-crafted schema linking examples using Basic/DIN-SQL format.
var DefaultFewShotExamples = []FewShotExample{
	{
		Question:   "How many users registered in January 2024?",
		SchemaText: "table 'users' with columns: user_id (INTEGER), name (TEXT), email (TEXT), created_at (DATE)\ntable 'products' with columns: product_id (INTEGER), name (TEXT), price (DECIMAL), stock (INTEGER)\ntable 'orders' with columns: order_id (INTEGER), user_id (INTEGER), product_id (INTEGER), quantity (INTEGER), order_date (DATE)",
		Expected: map[string][]string{
			"users":  {"user_id", "created_at"},
			"orders": {"user_id", "order_date"},
		},
	},
	{
		Question: "Find the top 5 customers by total order amount.",
		SchemaText: `table 'customers' with columns: customer_id (INTEGER), name (TEXT), email (TEXT)
table 'orders' with columns: order_id (INTEGER), customer_id (INTEGER), total (DECIMAL), status (TEXT), order_date (DATE)
table 'order_items' with columns: item_id (INTEGER), order_id (INTEGER), product_id (INTEGER), quantity (INTEGER), price (DECIMAL)`,
		Expected: map[string][]string{
			"customers": {"customer_id", "name"},
			"orders":    {"customer_id", "total"},
		},
	},
	{
		Question:   "What is the average salary by department?",
		SchemaText: "table 'employees' with columns: emp_id (INTEGER), name (TEXT), department (TEXT), salary (DECIMAL), hire_date (DATE)\ntable 'departments' with columns: dept_id (INTEGER), name (TEXT), location (TEXT)",
		Expected: map[string][]string{
			"employees": {"department", "salary"},
		},
	},
}

// FewShotExample represents a schema linking demonstration.
type FewShotExample struct {
	Question   string
	SchemaText string
	Evidence   string // optional hint/evidence from the BIRD dataset
	Expected   map[string][]string
}

// BuildSchemaLinkingMessages builds the few-shot message list for schema linking,
// using the paper's exact example format with Evidence field support.
func BuildSchemaLinkingMessages(examples []FewShotExample) []llm.Message {
	var msgs []llm.Message
	for _, ex := range examples {
		exampleLines := []string{
			"==========",
			"[Database schema description]",
			ex.SchemaText,
			"[Question]",
			ex.Question,
			"[Evidence]",
			ex.Evidence,
			"[Answer]",
			formatExampleJSON(ex.Expected),
			"Question Solved.",
			"==========",
		}
		msgs = append(msgs, llm.NewUserMessage(strings.Join(exampleLines, "\n")))
	}
	return msgs
}

func formatExampleJSON(m map[string][]string) string {
	var sb strings.Builder
	sb.WriteString("{\n")
	i := 0
	for tbl, cols := range m {
		sb.WriteString(`  "`)
		sb.WriteString(tbl)
		sb.WriteString(`": ["`)
		for j, col := range cols {
			if j > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(`"`)
			sb.WriteString(col)
			sb.WriteString(`"`)
		}
		sb.WriteString("]")
		i++
		if i < len(m) {
			sb.WriteString(",\n")
		} else {
			sb.WriteString("\n")
		}
	}
	sb.WriteString("}")
	return sb.String()
}

// FormatPrompt builds the full schema linking prompt using the paper's exact format.
// It embeds few-shot examples in the system prompt and uses the paper's structured
// user prompt template that includes the evidence/hint field.
//
// model is used to gate Gemini-specific JSON formatting hints (double quotes for
// keys/values), since the Gemini family historically needed them for reliable
// JSON output.
func FormatPrompt(question, schemaText, evidence, model, schemaFormat string, examples []FewShotExample) []llm.Message {
	var msgs []llm.Message

	systemText := SystemPrompt
	for _, ex := range examples {
		exampleLines := []string{
			"==========",
			"[Database schema description]",
			ex.SchemaText,
			"[Question]",
			ex.Question,
			"[Evidence]",
			ex.Evidence,
			"[Answer]",
			formatExampleJSON(ex.Expected),
			"Question Solved.",
			"==========",
		}
		systemText += strings.Join(exampleLines, "\n") + "\n"
	}

	msgs = append(msgs, llm.NewSystemMessage(systemText))

	// Paper's exact user prompt template
	userPrompt := fmt.Sprintf(`Actual case you need to answer:
[Database schema description]
%s
[Question]
%s
[Evidence]
%s

Before providing the final answer, analyze the question thoroughly using these steps:

1. IDENTIFY ALL ENTITIES: What entities (people, objects, concepts) are mentioned or implied in the question?

2. EXPLORE ALL TABLE PATHS: For each entity, identify ALL tables that might store information about it or be connected to it.

3. CONSIDER ALL JOIN PATHS: Think about how tables might need to be connected through direct or multi-step joins.

4. IDENTIFY REFERENCE TABLES: Include any lookup tables, mapping tables, or reference tables that might be needed.

5. CONSIDER ALTERNATIVE DATA SOURCES: Are there multiple tables that could provide similar information? Include ALL of them.

6. ANALYZE INDIRECT RELATIONSHIPS: Think about tables that aren't directly mentioned but might be needed to establish connections.

7. LIST ALL POTENTIALLY USEFUL COLUMNS: For each table, identify columns needed for any aspect of the query (filtering, joining, output, aggregation).

Remember to MAXIMIZE RECALL - include ANY table or column that could possibly be relevant, even if you're not certain. It's better to include too many tables than to miss important ones.

Please give me the reasoning steps first and then only the answer in a JSON markdown code block.`, schemaText, question, evidence)

	// For Gemini models, add the double-quote JSON instruction.
	// Gate on the model name (not the schema format) — the schema format is a
	// representation enum (DDL/MSchema/...) and never contains "gemini".
	if strings.Contains(strings.ToLower(model), "gemini") {
		userPrompt += "\nUse double quotes for keys and values in the JSON output."
	}

	msgs = append(msgs, llm.NewUserMessage(userPrompt))
	return msgs
}

// SchemaLinkOption configures a SchemaLinker after construction.
type SchemaLinkOption func(*SchemaLinker)

// WithTimeout sets a per-call deadline for schema linking calls.
func WithTimeout(d time.Duration) SchemaLinkOption {
	return func(l *SchemaLinker) { l.timeout = d }
}

// SchemaLinker performs schema linking using an LLM.
type SchemaLinker struct {
	client   llm.Client
	model    string
	format   representation.Format
	examples []FewShotExample
	timeout  time.Duration
}

// NewSchemaLinker creates a new schema linker.
// It selects few-shot examples matching the given format, following the Python reference
// implementation's approach of matching example format to target format.
// Falls back to DefaultFewShotExamples (Basic/DIN-SQL) for unrecognized formats.
func NewSchemaLinker(client llm.Client, model string, format representation.Format, examples []FewShotExample) *SchemaLinker {
	if examples != nil {
		return &SchemaLinker{
			client:   client,
			model:    model,
			format:   format,
			examples: examples,
		}
	}
	// Select format-specific examples, matching the Python reference implementation.
	selected := GetSchemaLinkExamples(format)
	return &SchemaLinker{
		client:   client,
		model:    model,
		format:   format,
		examples: selected,
	}
}

// SchemaLinkResult holds the output of schema linking.
type SchemaLinkResult struct {
	LinkedTables  map[string]bool
	LinkedColumns map[string]map[string]bool
}

// Link performs schema linking: given a question, schema in a specific representation,
// and optional evidence/hint, returns the predicted linked tables and columns.
func (l *SchemaLinker) Link(ctx context.Context, question string, s schema.Schema, format representation.Format) (*SchemaLinkResult, error) {
	return l.LinkWithEvidence(ctx, question, s, format, "")
}

// LinkWithEvidence performs schema linking with an evidence/hint string.
// The evidence is used to guide the schema linker, especially for ambiguous queries.
// Options such as WithTimeout control per-call behavior.
func (l *SchemaLinker) LinkWithEvidence(ctx context.Context, question string, s schema.Schema, format representation.Format, evidence string, opts ...SchemaLinkOption) (*SchemaLinkResult, error) {
	for _, opt := range opts {
		opt(l)
	}

	repr := representation.New(format)
	schemaText := repr.Represent(s)

	msgs := FormatPrompt(question, schemaText, evidence, l.model, format.String(), l.examples)

	chatReq := llm.ChatRequest{
		Model:    l.model,
		Messages: msgs,
		Temp:     0,
		Timeout:  l.timeout,
	}
	resp, err := l.client.Chat(ctx, chatReq)
	if err != nil {
		return nil, err
	}

	return ParseLinkResult(resp.Content)
}
