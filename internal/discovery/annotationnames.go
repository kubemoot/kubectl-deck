package discovery

// AnnotationNames are the annotation names deck reads, for the commands that print them. Each field is the constant the
// discovery code reads, so a name that changes here changes everywhere and no second list exists.
type AnnotationNames struct {
	Enabled, Name, Group, Description, Href string
	TargetPort, LocalPort, Path, User       string
	CredentialRef, Forward                  string
}

// Annotations holds the names of every annotation deck and Homepage read on a Service.
var Annotations = AnnotationNames{
	Enabled: annEnabled, Name: annName, Group: annGroup, Description: annDescription, Href: annHref,
	TargetPort: annTargetPort, LocalPort: annLocalPort, Path: annPath, User: annUser,
	CredentialRef: annCredential, Forward: annForward,
}

// EnabledValue is the value of the enabled annotation that puts an object in the menu.
const EnabledValue = trueValue
