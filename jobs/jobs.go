package jobs

var All = []any{
	Ping{},
	ProcessItem{},
	PruneRawHTML{},
	SweepItems{},
	EnrichItem{},
	SummarizeItem{},
	UpdateTaste{},
	CreateEventPartitions{},
	RescoreItem{},
	ShadowScoreItem{},
	PickEvalSample{},
	DiscoverSource{},
	BackfillLabel{},
	LabelItem{},
	TranslateLabel{},
	RollUpStats{},
	PruneConversations{},
	FetchItemImage{},
	WriteExpanderDraft{},
}
