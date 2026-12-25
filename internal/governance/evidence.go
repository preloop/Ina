package governance

// All references except digests and commits are local aliases. Pointers distinguish
// an explicit zero count or false observation from missing evidence.
type hostedEvidence struct {
	Version     int    `json:"version"`
	InputSHA256 string `json:"input_sha256"`
	Deployment  struct {
		ImageDigest      string `json:"image_digest"`
		SourceSHA        string `json:"source_sha"`
		DeploymentCommit string `json:"deployment_commit"`
		Method           string `json:"method"`
		ObservedAt       string `json:"observed_at"`
		Timing           string `json:"timing"`
	} `json:"deployment"`
	Credential struct {
		ID         string `json:"id"`
		Agent      string `json:"agent"`
		Assignment string `json:"assignment"`
	} `json:"credential"`
	Assignment struct {
		ID      string `json:"id"`
		Dataset string `json:"dataset"`
		ToolSet string `json:"tool_set"`
	} `json:"assignment"`
	ToolSet struct {
		ID             string `json:"id"`
		ReadTool       string `json:"read_tool"`
		WriteTool      string `json:"write_tool"`
		RevisionDigest string `json:"revision_digest"`
	} `json:"tool_set"`
	Selection struct {
		Before  selection `json:"before"`
		Between selection `json:"between"`
		After   selection `json:"after"`
	} `json:"selection"`
	Read call `json:"read"`
	Hold struct {
		call
		Marker string `json:"marker"`
	} `json:"hold"`
	Votes     []vote `json:"votes"`
	Execution struct {
		Kind            string `json:"kind"`
		Audit           string `json:"audit"`
		ApprovedRequest string `json:"approved_request"`
		Marker          string `json:"marker"`
		At              string `json:"at"`
		FinalEvent      string `json:"final_event"`
	} `json:"execution"`
	Receiver struct {
		ApprovedMarker  string `json:"approved_marker"`
		ApprovedCount   *int   `json:"approved_count"`
		BeforeVoteCount *int   `json:"before_vote_count"`
		DeclinedMarker  string `json:"declined_marker"`
		DeclinedCount   *int   `json:"declined_count"`
		ObservedAt      string `json:"observed_at"`
	} `json:"receiver"`
	Refused struct {
		call
		Tool   string `json:"tool"`
		Reason string `json:"reason"`
		At     string `json:"at"`
	} `json:"refused"`
	Declined struct {
		call
		Tool     string `json:"tool"`
		Marker   string `json:"marker"`
		HeldAt   string `json:"held_at"`
		At       string `json:"at"`
		Terminal string `json:"terminal"`
		Executed *bool  `json:"executed"`
	} `json:"declined"`
}

type selection struct {
	Assignment     string `json:"assignment"`
	ToolSet        string `json:"tool_set"`
	RevisionDigest string `json:"revision_digest"`
	At             string `json:"at"`
}

type call struct {
	Credential string `json:"credential"`
	Request    string `json:"request"`
	Audit      string `json:"audit"`
}

type vote struct {
	Audit    string `json:"audit"`
	Request  string `json:"request"`
	Reviewer string `json:"reviewer"`
	Decision string `json:"decision"`
	At       string `json:"at"`
	Scripted *bool  `json:"scripted"`
}
