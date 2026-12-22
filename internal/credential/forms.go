package credential

// AnnotationForms names the forms a credential annotation accepts, with placeholders, for the text that tells a person
// what to write. It is built from the prefixes ParseAnnotation reads.
const AnnotationForms = prefixSecret + "<name>/<key> or " + prefixToken + "<serviceaccount>"
