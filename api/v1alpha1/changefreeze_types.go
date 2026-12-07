package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +kubebuilder:validation:Enum=Block;ScaleDown
type Action string

const (
	Block     Action = "Block"
	ScaleDown Action = "ScaleDown"
)

// +kubebuilder:validation:Pattern=`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`
type Date string

// +kubebuilder:validation:XValidation:rule="has(self.country) != has(self.market)",message="set exactly one of country or market"
// +kubebuilder:validation:XValidation:rule="!has(self.subdivision) || has(self.country)",message="subdivision requires a country"
type Calendar struct {
	// +kubebuilder:validation:Pattern=`^[A-Z]{2}$`
	Country string `json:"country,omitempty"`
	// +kubebuilder:validation:MaxLength=12
	Subdivision string `json:"subdivision,omitempty"`
	// +kubebuilder:validation:MaxItems=10
	Categories []string `json:"categories,omitempty"`
	// +kubebuilder:validation:Pattern=`^[A-Z0-9]{4}$`
	Market string `json:"market,omitempty"`
}

// +kubebuilder:validation:Enum=Monday;Tuesday;Wednesday;Thursday;Friday;Saturday;Sunday
type Weekday string

// +kubebuilder:validation:Pattern=`^([01][0-9]|2[0-3]):[0-5][0-9]$`
// +kubebuilder:validation:MaxLength=5
type Clock string

// +kubebuilder:validation:XValidation:rule="self.start != self.end",message="start and end must differ"
type BusinessHours struct {
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=7
	Days  []Weekday `json:"days"`
	Start Clock     `json:"start"`
	End   Clock     `json:"end"`
	// TimeZone is an IANA time zone such as America/New_York or UTC.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	TimeZone string `json:"timeZone"`
}

type Selector struct {
	// Namespaces limits the policy to the listed namespaces. An empty list matches all namespaces.
	// +listType=set
	// +kubebuilder:validation:MaxItems=100
	Namespaces []string `json:"namespaces,omitempty"`
	// LabelSelector matches workload metadata labels.
	LabelSelector *metav1.LabelSelector `json:"labelSelector,omitempty"`
}

type ChangeFreezeSpec struct {
	// +kubebuilder:validation:MaxItems=10
	Calendars     []Calendar     `json:"calendars,omitempty"`
	BusinessHours *BusinessHours `json:"businessHours,omitempty"`
	// +listType=set
	// +kubebuilder:validation:MaxItems=365
	ExtraDates []Date `json:"extraDates,omitempty"`
	// AllowedDates override every freeze reason for this policy.
	// +listType=set
	// +kubebuilder:validation:MaxItems=365
	AllowedDates []Date    `json:"allowedDates,omitempty"`
	Selector     *Selector `json:"selector,omitempty"`
	// +kubebuilder:default=Block
	Action Action `json:"action,omitempty"`
}

type ChangeFreezeStatus struct {
	Active          bool         `json:"active"`
	NextFreezeStart *metav1.Time `json:"nextFreezeStart,omitempty"`
	NextFreezeEnd   *metav1.Time `json:"nextFreezeEnd,omitempty"`
	BlockedChanges  int64        `json:"blockedChanges,omitempty"`
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster,shortName=freeze
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Active",type=boolean,JSONPath=".status.active"
// +kubebuilder:printcolumn:name="Action",type=string,JSONPath=".spec.action"
// +kubebuilder:printcolumn:name="Blocked",type=integer,JSONPath=".status.blockedChanges"
type ChangeFreeze struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ChangeFreezeSpec   `json:"spec,omitempty"`
	Status            ChangeFreezeStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true
type ChangeFreezeList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ChangeFreeze `json:"items"`
}

func init() {
	SchemeBuilder.Register(&ChangeFreeze{}, &ChangeFreezeList{})
}
