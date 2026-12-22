package collector

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Minimal wire types of the Kubernetes objects the collector reads. Decoding
// fails closed (ADR 0005): a workload without a pod template or a pod
// without containers is an error, never "no images".

type meta struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
}

type container struct {
	Name  string `json:"name"`
	Image string `json:"image"`
}

type podSpec struct {
	Containers          []container `json:"containers"`
	InitContainers      []container `json:"initContainers"`
	EphemeralContainers []container `json:"ephemeralContainers"`
}

func (s *podSpec) all() []container {
	out := append([]container(nil), s.Containers...)
	out = append(out, s.InitContainers...)
	return append(out, s.EphemeralContainers...)
}

type containerStatus struct {
	Name    string `json:"name"`
	ImageID string `json:"imageID"`
}

type podTemplate struct {
	Spec *podSpec `json:"spec"`
}

func validSpec(m meta, spec *podSpec) error {
	if m.Name == "" {
		return errors.New("object without metadata.name")
	}
	if spec == nil || len(spec.Containers) == 0 {
		return fmt.Errorf("%s/%s: no pod spec or no containers", m.Namespace, m.Name)
	}
	for _, c := range spec.all() {
		if c.Image == "" {
			return fmt.Errorf("%s/%s: container %q without image", m.Namespace, m.Name, c.Name)
		}
	}
	return nil
}

func decodePod(raw json.RawMessage) (object, error) {
	var p struct {
		Metadata meta     `json:"metadata"`
		Spec     *podSpec `json:"spec"`
		Status   struct {
			ContainerStatuses          []containerStatus `json:"containerStatuses"`
			InitContainerStatuses      []containerStatus `json:"initContainerStatuses"`
			EphemeralContainerStatuses []containerStatus `json:"ephemeralContainerStatuses"`
		} `json:"status"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return object{}, err
	}
	if err := validSpec(p.Metadata, p.Spec); err != nil {
		return object{}, err
	}
	st := append(append(p.Status.ContainerStatuses, p.Status.InitContainerStatuses...), p.Status.EphemeralContainerStatuses...)
	return object{meta: p.Metadata, specs: []*podSpec{p.Spec}, statuses: st}, nil
}

// decodeTemplate reads spec.template.spec (Deployment, ReplicaSet,
// StatefulSet, DaemonSet, Job).
func decodeTemplate(raw json.RawMessage) (object, error) {
	var o struct {
		Metadata meta `json:"metadata"`
		Spec     struct {
			Template *podTemplate `json:"template"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(raw, &o); err != nil {
		return object{}, err
	}
	if o.Spec.Template == nil {
		return object{}, fmt.Errorf("%s/%s: no spec.template", o.Metadata.Namespace, o.Metadata.Name)
	}
	return withSpec(o.Metadata, o.Spec.Template.Spec)
}

func withSpec(m meta, spec *podSpec) (object, error) {
	if err := validSpec(m, spec); err != nil {
		return object{}, err
	}
	return object{meta: m, specs: []*podSpec{spec}}, nil
}

// decodeCronJob reads spec.jobTemplate.spec.template.spec.
func decodeCronJob(raw json.RawMessage) (object, error) {
	var o struct {
		Metadata meta `json:"metadata"`
		Spec     struct {
			JobTemplate *struct {
				Spec struct {
					Template *podTemplate `json:"template"`
				} `json:"spec"`
			} `json:"jobTemplate"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(raw, &o); err != nil {
		return object{}, err
	}
	if o.Spec.JobTemplate == nil || o.Spec.JobTemplate.Spec.Template == nil {
		return object{}, fmt.Errorf("%s/%s: no spec.jobTemplate.spec.template", o.Metadata.Namespace, o.Metadata.Name)
	}
	return withSpec(o.Metadata, o.Spec.JobTemplate.Spec.Template.Spec)
}
