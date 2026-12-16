#!/bin/sh

# NOTE that Excellent2.g4 isn't used and is only there for historical records

antlr -Dlanguage=Go ContactQL.g4 -o gen/contactql -package gen -visitor
# galop (https://github.com/martianoff/galop/releases, 0.10.1) writes a faster drop-in
# subclass of the ANTLR ContactQL parser above: NewContactQLGalopLexer and NewContactQLGalopParser
galop -Dflavor=antlr ContactQL.g4 -o gen/contactql -package gen
antlr -Dlanguage=Go Excellent1.g4 -o gen/excellent1 -package gen -visitor
antlr -Dlanguage=Go Excellent3.g4 -o gen/excellent3 -package gen -visitor