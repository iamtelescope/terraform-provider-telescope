package sources

import (
	"context"
	"math"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

const (
	kindClickHouse = "clickhouse"
	kindStarRocks  = "starrocks"
	kindDocker     = "docker"
	kindKubernetes = "kubernetes"

	typeLogs    = "logs"
	typeGeneric = "generic"
)

var (
	kinds             = []string{kindClickHouse, kindStarRocks, kindDocker, kindKubernetes}
	dockerDefaults    = []string{"stream", "container_name", "body"}
	kubernetesDefault = []string{"pod", "container", "body"}
)

func emptyString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:            true,
		Computed:            true,
		Default:             stringdefault.StaticString(""),
		MarkdownDescription: description,
	}
}

func rowFilter(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:            true,
		Computed:            true,
		Default:             stringdefault.StaticString(""),
		MarkdownDescription: description,
		Validators:          []validator.String{shared.Trimmed()},
	}
}

func falseBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional:            true,
		Computed:            true,
		Default:             booldefault.StaticBool(false),
		MarkdownDescription: description,
	}
}

func emptyStringList(description string) schema.ListAttribute {
	return schema.ListAttribute{
		Optional:            true,
		Computed:            true,
		ElementType:         types.StringType,
		Default:             listdefault.StaticValue(types.ListValueMust(types.StringType, []attr.Value{})),
		MarkdownDescription: description,
	}
}

func staticStringList(values []string) types.List {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.ListValueMust(types.StringType, elems)
}

func emptyObjectList(object schema.NestedAttributeObject) types.List {
	return types.ListValueMust(object.Type(), []attr.Value{})
}

func columnNames() []validator.String {
	return []validator.String{stringvalidator.LengthAtLeast(1), shared.Trimmed()}
}

var columnObject = schema.NestedAttributeObject{
	Attributes: map[string]schema.Attribute{
		"type": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The type of the column in the database, for example `DateTime64(3)` or `String`.",
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"display_name": emptyString("The name people see; empty means the column name."),
		"description": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             stringdefault.StaticString(""),
			MarkdownDescription: "What the column holds.",
			Validators:          []validator.String{shared.Trimmed()},
		},
		"autocomplete": falseBool("Offer the values of the column in the query editor."),
		"suggest":      falseBool("Suggest the column in the query editor."),
		"json_string":  falseBool("The column holds JSON as a string."),
		"group_by":     falseBool("The graph can be grouped by the column."),
		"facet":        falseBool("Show the column as a facet. The time column cannot be one."),
		"values":       emptyStringList("A fixed list of values for the query editor."),
	},
}

var scopeSourceObject = schema.SingleNestedAttribute{
	Optional:            true,
	MarkdownDescription: "Take the values from a column of another source. Conflicts with `list`.",
	Attributes: map[string]schema.Attribute{
		"source": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The slug of the source that holds the values.",
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"column": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The column of that source.",
			Validators:          columnNames(),
		},
		"filter": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             stringdefault.StaticString(""),
			MarkdownDescription: "A FlyQL filter on that source.",
			Validators:          []validator.String{shared.Trimmed()},
		},
		"letter_case": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             stringdefault.StaticString(""),
			MarkdownDescription: "Change the letter case of the values: `lower`, `upper`, or empty to keep it.",
			Validators:          []validator.String{stringvalidator.OneOf("", "lower", "upper")},
		},
	},
}

var scopeObject = schema.NestedAttributeObject{
	Attributes: map[string]schema.Attribute{
		"column": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The column that limits the reads. Not the time or the date column.",
			Validators:          columnNames(),
		},
		"required":           falseBool("A query must give a value for the field."),
		"depends_on":         emptyString("The column of an earlier scope field with the same values source."),
		"allow_other_values": falseBool("Accept values that are not in `list` or `source`. Needs one of them."),
		"list": schema.ListAttribute{
			Optional:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "The fixed values. Conflicts with `source`.",
			Validators: []validator.List{
				listvalidator.SizeAtLeast(1),
				listvalidator.UniqueValues(),
				listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1), shared.Trimmed()),
				listvalidator.ConflictsWith(path.MatchRelative().AtParent().AtName("source")),
			},
		},
		"source": scopeSourceObject,
	},
}

func defaultChosen(description string) schema.ListAttribute {
	return schema.ListAttribute{
		Required:            true,
		ElementType:         types.StringType,
		MarkdownDescription: description,
		Validators: []validator.List{
			listvalidator.SizeAtLeast(1),
			listvalidator.ValueStringsAre(columnNames()...),
		},
	}
}

func sqlAttributes(kind string) map[string]schema.Attribute {
	attrs := map[string]schema.Attribute{
		"database": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The database of the table.",
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"table": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The table with the logs.",
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"settings":        emptyString("Query settings added to every read."),
		"order_by":        emptyString("The `ORDER BY` of the reads; empty means by the time column."),
		"row_filter":      rowFilter("A SQL condition that every row of the source must match, for example `tenant_id = 10`. It is added to the `WHERE` of every query. Telescope checks it with a query to the table when it is set or changed, so the database must be available then, and the caller needs the permission `use` to change it on an existing source. It does not limit a person who can run raw queries."),
		"time_column":     emptyString("The time column. Required when `type` is `logs`."),
		"date_column":     emptyString("The date column that helps the database skip parts of the table."),
		"severity_column": emptyString("The column with the severity. Must be empty when `type` is `generic`."),
		"columns": schema.MapNestedAttribute{
			Required:            true,
			MarkdownDescription: "The columns of the source, by name.",
			NestedObject:        columnObject,
			Validators: []validator.Map{
				mapvalidator.SizeAtLeast(1),
				mapvalidator.KeysAre(columnNames()...),
			},
		},
		"default_chosen_columns": defaultChosen("The columns the explorer shows at first, in order."),
		"scope": schema.ListNestedAttribute{
			Optional:            true,
			Computed:            true,
			Default:             listdefault.StaticValue(emptyObjectList(scopeObject)),
			MarkdownDescription: "The fields that limit what a query reads. Only for `type = \"logs\"`.",
			NestedObject:        scopeObject,
		},
		"graph_window": schema.StringAttribute{
			Optional:            true,
			CustomType:          shared.DurationType,
			MarkdownDescription: "The time range of one graph query, in whole seconds and at least `1m`. Not set means one query for the whole range.",
			PlanModifiers:       []planmodifier.String{shared.KeepKind(shared.KindDuration)},
		},
		"graph_parallel_queries": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			Default:             int64default.StaticInt64(0),
			MarkdownDescription: "How many graph queries run at the same time, `0` to `16`.",
			Validators:          []validator.Int64{int64validator.Between(0, 16)},
		},
	}
	if kind == kindStarRocks {
		attrs["catalog"] = schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The catalog of the table.",
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		}
	}
	return attrs
}

var severityRulesAttribute = schema.SingleNestedAttribute{
	Optional:            true,
	MarkdownDescription: "How to get the severity from a log line.",
	Attributes: map[string]schema.Attribute{
		"extract": schema.ListNestedAttribute{
			Optional:            true,
			Computed:            true,
			Default:             listdefault.StaticValue(emptyObjectList(extractObject)),
			MarkdownDescription: "Rules that find the severity, tried in order.",
			NestedObject:        extractObject,
		},
		"remap": schema.ListNestedAttribute{
			Optional:            true,
			Computed:            true,
			Default:             listdefault.StaticValue(emptyObjectList(remapObject)),
			MarkdownDescription: "Rules that change a found value, tried in order.",
			NestedObject:        remapObject,
		},
	},
}

var extractObject = schema.NestedAttributeObject{
	Attributes: map[string]schema.Attribute{
		"type": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "`json` or `regex`.",
			Validators:          []validator.String{stringvalidator.OneOf("json", "regex")},
		},
		"path": schema.ListAttribute{
			Optional:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "The path to the value in the JSON line. Required for `json`.",
			Validators:          []validator.List{listvalidator.SizeAtLeast(1)},
		},
		"pattern": emptyString("The regular expression. Required for `regex`."),
		"group": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			Default:             int64default.StaticInt64(0),
			MarkdownDescription: "The group of the regular expression with the value.",
			Validators:          []validator.Int64{int64validator.Between(0, math.MaxInt32)},
		},
		"case_insensitive": falseBool("Match without regard to letter case."),
	},
}

var remapObject = schema.NestedAttributeObject{
	Attributes: map[string]schema.Attribute{
		"pattern": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The regular expression that the found value must match.",
		},
		"value": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The severity to use instead.",
		},
		"case_insensitive": falseBool("Match without regard to letter case."),
	},
}

func streamAttributes(kind string) map[string]schema.Attribute {
	defaults, example := dockerDefaults, "`container_name = \"api\"`"
	if kind == kindKubernetes {
		defaults, example = kubernetesDefault, "`namespace = \"team-a\"`"
	}
	attrs := map[string]schema.Attribute{
		"default_chosen_columns": schema.ListAttribute{
			Optional:            true,
			Computed:            true,
			ElementType:         types.StringType,
			Default:             listdefault.StaticValue(staticStringList(defaults)),
			MarkdownDescription: "The columns the explorer shows at first, in order.",
			Validators: []validator.List{
				listvalidator.SizeAtLeast(1),
				listvalidator.ValueStringsAre(columnNames()...),
			},
		},
		"severity_rules": severityRulesAttribute,
		"row_filter":     rowFilter("A FlyQL condition that every row of the source must match, for example " + example + ". It is added to the query of every read and live stream."),
		"column_descriptions": schema.MapAttribute{
			Optional:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "Own descriptions of the fixed columns, by column name. A column that is not here gets the built-in description.",
			Validators: []validator.Map{
				mapvalidator.KeysAre(columnNames()...),
				mapvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1), shared.Trimmed()),
			},
		},
	}
	if kind == kindKubernetes {
		attrs["namespace"] = emptyString("The namespace to read; empty means the selectors decide.")
		attrs["namespace_label_selector"] = emptyString("A label selector of namespaces.")
		attrs["namespace_field_selector"] = emptyString("A field selector of namespaces.")
		attrs["pod_label_selector"] = emptyString("A label selector of pods.")
		attrs["pod_field_selector"] = emptyString("A field selector of pods.")
		attrs["max_streams"] = schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			Default:             int64default.StaticInt64(0),
			MarkdownDescription: "The most log streams one read opens; `0` means the server default.",
			Validators:          []validator.Int64{int64validator.Between(0, 100000)},
		}
	}
	return attrs
}

func kindAttribute(kind, description string, attrs map[string]schema.Attribute) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:            true,
		MarkdownDescription: description + " Exactly one kind block is set; a change of the kind makes a new source.",
		Attributes:          attrs,
		PlanModifiers: []planmodifier.Object{
			objectplanmodifier.RequiresReplaceIf(kindChanged, "A change of the kind makes a new source.", "A change of the kind makes a new source."),
		},
	}
}

func kindChanged(_ context.Context, req planmodifier.ObjectRequest, resp *objectplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = req.StateValue.IsNull() != req.PlanValue.IsNull()
}

func resourceSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "A source: a place with logs that people can query, on a connection of the same kind.",
		Attributes: map[string]schema.Attribute{
			"id": shared.IDSchema("The slug, the import ID."),
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The address of the source. A change makes a new source.",
				Validators:          shared.SlugValidators(),
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The name people see.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1), shared.Trimmed()},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "What the source is for.",
				Validators:          []validator.String{shared.Trimmed()},
			},
			"connection_slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The slug of the connection. It must be of the same kind as the source.",
				Validators:          shared.SlugValidators(),
			},
			"type": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(typeLogs),
				MarkdownDescription: "`logs` or `generic`. A `generic` source is a plain table with no time or severity and is only for `clickhouse` and `starrocks`. A change makes a new source.",
				Validators:          []validator.String{stringvalidator.OneOf(typeLogs, typeGeneric)},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"execute_query_on_open": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Run the query when the explorer opens. Not set means `true`, and `false` for `kubernetes`.",
			},
			shared.ManagedByAttribute: shared.ManagedBySchema(),
			kindClickHouse:            kindAttribute(kindClickHouse, "A table in ClickHouse.", sqlAttributes(kindClickHouse)),
			kindStarRocks:             kindAttribute(kindStarRocks, "A table in StarRocks.", sqlAttributes(kindStarRocks)),
			kindDocker:                kindAttribute(kindDocker, "The containers of a Docker host.", streamAttributes(kindDocker)),
			kindKubernetes:            kindAttribute(kindKubernetes, "The pods of a Kubernetes cluster.", streamAttributes(kindKubernetes)),
		},
	}
}
