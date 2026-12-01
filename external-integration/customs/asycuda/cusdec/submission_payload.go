package cusdec

import (
	"fmt"
	"strings"
	"time"

	"github.com/OpenNSW/nsw-srilanka/external-integration/customs/asycuda/nswid"

	"github.com/OpenNSW/nsw-srilanka/external-integration/customs/asycuda/document"
)

// The SLC Edge CusDec submission payload, per Annex A of the ASYCUDA ↔ NSW
// Interface Specification v1.5.
//
// The trader form (customs-cusdec--user-form in one-trade-artifacts) is shaped
// around the ASYCUDA World data-entry screens — identification / traders /
// tarification — while Annex A is shaped around the SAD segments. BuildPayload
// below is the translation between the two; nothing else in the flow should
// need to know either shape.
//
// One place where Annex A and the working sample payload disagree, resolved in
// favour of the sample because it is what the endpoint actually accepts:
//
//   - Annex A names the remittance block "Remittance. 1" (singular); the
//     accepted payload sends "remittances" as an array.
type Submission struct {
	Properties          Properties   `json:"properties"`
	BaseGeneralSegment  BaseSegment  `json:"baseGeneralSegment"`
	GeneralSegment      GeneralSeg   `json:"generalSegment"`
	GoodsShipments      []GoodsItem  `json:"goodsShipments"`
	Remittances         []Remittance `json:"remittances"`
	SupportingDocuments []SupportDoc `json:"supportingDocuments,omitempty"`
}

// Properties is Annex A's properties block: who is submitting, and the
// identifier that tells one logical submission from another (§2.2). See
// nswid.For for how that identifier is derived and why.
type Properties struct {
	Submitter string `json:"submitter"`
	NswID     string `json:"nswId"`
}

// Amount is Annex A §4.3 AmountType. CurrencyID is omitted when empty: the
// spec makes it mandatory only where a value is present, and unused cost
// lines are sent as {"value":0}.
type Amount struct {
	Value      float64 `json:"value"`
	CurrencyID string  `json:"currencyID,omitempty"`
}

// Measure is Annex A §4.4 MeasureType.
type Measure struct {
	Value    float64 `json:"value"`
	UnitCode string  `json:"unitCode,omitempty"`
}

// Valuation is §4.2 CustomsValuation, the customs-value breakdown carried by
// both the general segment (totalCustomsValuation) and each item
// (customsValue). Every element is an Amount (§4.3).
//
// Spec v1.6 typed both fields as a bare AmountType and this package followed
// the accepted payload instead; v1.7 adds §4.2 and the two now agree.
type Valuation struct {
	ChargeAmount    Amount `json:"chargeAmount"`
	ExternalFreight Amount `json:"externalFreight"`
	InternalFreight Amount `json:"internalFreight"`
	Insurance       Amount `json:"insurance"`
	OtherCost       Amount `json:"otherCost"`
	Deductions      Amount `json:"deductions"`
}

type Party struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Address     string `json:"address"`
	CountryCode string `json:"countryCode"`
}

type BaseSegment struct {
	DeclarationType      string `json:"declarationType"`
	DeclarationProcedure string `json:"declarationProcedure"`
	DeclarationMode      string `json:"declarationMode"`
	OfficeCode           string `json:"officeCode"`
	ManifestRegNumber    string `json:"manifestRegNumber"`
	Importer             Party  `json:"importer"`
	Exporter             Party  `json:"exporter"`
	DeclarantCode        string `json:"declarantCode"`
}

type GeneralSeg struct {
	NumberOfItems                  int       `json:"numberOfItems"`
	NumberOfPackages               int       `json:"numberOfPackages"`
	CountryOfExportCode            string    `json:"countryOfExportCode"`
	CountryOfDestination           string    `json:"countryOfDestination"`
	CountryFirstDestination        string    `json:"countryFirstDestination"`
	TransportVesselName            string    `json:"transportVesselName"`
	TransportVesselNameNationality string    `json:"transportVesselNameNationality"`
	TransportVoyageName            string    `json:"transportVoyageName"`
	TransportVoyageNameNationality string    `json:"transportVoyageNameNationality"`
	DeliveryTerms                  string    `json:"deliveryTerms"`
	DeliveryTermsPlace             string    `json:"deliveryTermsPlace"`
	ModeOfTransportAtBorder        string    `json:"modeOfTransportAtBorder"`
	PlaceOfDischarge               string    `json:"placeOfDischarge"`
	BorderOffice                   string    `json:"borderOffice"`
	TotalCustomsValuation          Valuation `json:"totalCustomsValuation"`
	ContainerFlag                  bool      `json:"containerFlag"`
	NumberOfContainers             int       `json:"numberOfContainers"`
	LocationOfGoods                string    `json:"locationOfGoods,omitempty"` // optional in Annex A: left out when empty
	WarehouseCode                  string    `json:"warehouseCode"`
	WarehouseDelay                 int       `json:"warehouseDelay"`
	DeferredPayment                string    `json:"deferredPayment"`
}

type Commodity struct {
	CommercialDescription  string       `json:"commercialDescription"`
	CommercialDescription1 string       `json:"commercialDescription1"`
	CommodityDescription   string       `json:"commodityDescription"`
	Classification         string       `json:"classification"`
	GoodsMeasure           GoodsMeasure `json:"goodsMeasure"`
}

type GoodsMeasure struct {
	GrossMassMeasure Measure `json:"grossMassMeasure"`
	NetWeightMeasure Measure `json:"netWeightMeasure"`
	TariffQuantity   Measure `json:"tariffQuantity"`

	// The second and third unit of measure (Box 41). Annex A makes them optional,
	// so a pointer leaves the key out of the payload when the form has no such unit.
	TariffQuantity1 *Measure `json:"tariffQuantity1,omitempty"`
	TariffQuantity2 *Measure `json:"tariffQuantity2,omitempty"`
}

type GovernmentProcedure struct {
	ExtendedProcedure string `json:"extendedProcedure"`
	NationalProcedure string `json:"nationalProcedure"`
}

type GoodsItem struct {
	SequenceNumeric     int                 `json:"sequenceNumeric"`
	CustomsValue        Valuation           `json:"customsValue"`
	Commodity           Commodity           `json:"commodity"`
	GovernmentProcedure GovernmentProcedure `json:"governmentProcedure"`
	CountryOfOriginCode string              `json:"countryOfOriginCode"`
	GoodsPreference     string              `json:"goodsPreference"`
	ItemPackage         Measure             `json:"itemPackage"`
	Bol                 string              `json:"bol"`
	BolSplit            string              `json:"bolSplit"`
	MarksAndNumbers     string              `json:"marksAndNumbers"`
}

type Remittance struct {
	BankCode        string `json:"bankCode"`
	Reference       string `json:"reference"`
	TermsOfPayment  string `json:"termsOfPayment"`
	RemittanceValue Amount `json:"remittanceValue"`
}

// SupportDoc is one entry of the supportingDocuments array.
//
// The trader form groups supporting documents into two kinds, and the sequence
// number the endpoint expects differs between them:
//
//   - a scanned document, which carries documentCode, fileBase64 and fileName,
//     has a matching fileN part in the multipart request, and always travels
//     with sequenceNumber 0; and
//   - a metadata document, which references a document held elsewhere, needs
//     itemSequence, documentCode, documentId and dateAsString, attaches no
//     file, and is numbered from 1 upward.
//
// FileBase64 is the storage key passed through from the form unchanged (despite
// the name it is not encoded bytes; the bytes travel as the fileN part).
// FileName must match the filename on the corresponding fileN part (§6.1.2),
// which BuildPayload guarantees by deriving both from the same storage key.
type SupportDoc struct {
	SequenceNumber int    `json:"sequenceNumber"`
	DocumentCode   string `json:"documentCode"`
	FileBase64     string `json:"fileBase64,omitempty"`
	FileName       string `json:"fileName,omitempty"`

	// The metadata half. ItemSequence is the item the document applies to and
	// must match a goodsShipments[].sequenceNumeric in the same declaration; it
	// is forwarded as the string the form sends (e.g. "003"). DateAsString is
	// dd/MM/yyyy, which is not the ISO-8601 the rest of the interface uses.
	ItemSequence string `json:"itemSequence,omitempty"`
	DocumentID   string `json:"documentId,omitempty"`
	DateAsString string `json:"dateAsString,omitempty"`

	// storageKey is where the bytes live; it never reaches the wire. Empty for
	// a metadata document, which is what tells the two apart when the caller
	// collects the files to attach.
	storageKey string
}

// HasFile reports whether this entry expects a fileN part in the multipart
// request. A metadata document does not.
func (d SupportDoc) HasFile() bool { return d.storageKey != "" }

// Constants the form does not collect because they never vary for this flow.
const (
	// submitterChannel identifies NSW as the submitting channel.
	submitterChannel = "1"
	// declarationModeElectronic is fixed at "E"; Annex A rejects anything else.
	declarationModeElectronic = "E"
)

// BuildPayload translates a trader form submission into the Annex A payload and
// the list of documents to attach. The returned SupportDocs carry the storage
// key each file must be fetched from, in the same order as the payload's
// supportingDocuments array, so fileN and supportingDocuments[N-1] line up.
//
// Missing optional values become their zero value rather than an error: the
// endpoint validates the document on integration and reports field-level
// problems through the errors object, which produces a far better trader
// message than a local guess at what Customs will accept.
func BuildPayload(form map[string]any, previousEdgeID string) (Submission, []SupportDoc, error) {
	return buildDeclaration(form, previousEdgeID, false)
}

// buildDeclaration is BuildPayload with the supporting-document rules chosen by
// the caller. A submission maps documents strictly and attaches their files; a
// verify (forVerify) sends the entries without any file data and does not
// refuse one that is incomplete. See buildSupportDocs.
func buildDeclaration(form map[string]any, previousEdgeID string, forVerify bool) (Submission, []SupportDoc, error) {
	if len(form) == 0 {
		return Submission{}, nil, fmt.Errorf("customs: empty declaration form")
	}

	ident := document.Nested(form, "identification")
	traders := document.Nested(form, "traders")
	general := document.Nested(form, "generalInfo")
	transport := document.Nested(form, "transport")
	financial := document.Nested(form, "financial")
	valuation := document.Nested(form, "valuation")
	packages := document.Nested(form, "packages")

	exporter := document.Nested(traders, "exporter")
	consignee := document.Nested(traders, "consignee")
	declarant := document.Nested(traders, "declarant")

	items, err := buildItems(form)
	if err != nil {
		return Submission{}, nil, err
	}

	docs, err := buildSupportDocs(form, forVerify)
	if err != nil {
		return Submission{}, nil, err
	}

	sub := Submission{
		Properties: Properties{Submitter: submitterChannel},
		BaseGeneralSegment: BaseSegment{
			DeclarationType:      document.Str(ident, "declarationType"),
			DeclarationProcedure: document.Str(ident, "generalProcedureCode"),
			DeclarationMode:      declarationModeElectronic,
			OfficeCode:           document.Str(ident, "officeCode"),
			ManifestRegNumber:    document.Str(ident, "manifestRegNumber"),
			// The form collects the consignee, which is the importer in an
			// export declaration.
			Importer: Party{
				ID:          document.Str(consignee, "code"),
				Name:        document.Str(consignee, "name"),
				Address:     document.Str(consignee, "address"),
				CountryCode: document.Str(consignee, "countryCode"),
			},
			Exporter: Party{
				ID:          document.Str(exporter, "code"),
				Name:        document.Str(exporter, "name"),
				Address:     document.Str(exporter, "address"),
				CountryCode: document.Str(exporter, "countryCode"),
			},
			DeclarantCode: document.Str(declarant, "code"),
		},
		GeneralSegment: GeneralSeg{
			// Annex A defines this as the count of goodsShipments[], so it is
			// derived rather than collected — the two cannot disagree.
			NumberOfItems:                  len(items),
			NumberOfPackages:               integer(packages, "totalPackages"),
			CountryOfExportCode:            document.Str(general, "exportCountryCode"),
			CountryOfDestination:           document.Str(general, "destinationCountryCode"),
			CountryFirstDestination:        document.Str(general, "countryOfFirstDestination"),
			TransportVesselName:            document.Str(transport, "vesselName"),
			TransportVesselNameNationality: document.Str(transport, "transportNationality"),
			TransportVoyageName:            document.Str(transport, "voyageNo"),
			TransportVoyageNameNationality: document.Str(transport, "voyageNationality"),
			DeliveryTerms:                  document.Str(transport, "deliveryTermsCode"),
			DeliveryTermsPlace:             document.Str(transport, "deliveryTermsPlace"),
			ModeOfTransportAtBorder:        document.Str(transport, "modeOfTransport"),
			PlaceOfDischarge:               document.Str(transport, "placeOfDischargeCode"),
			BorderOffice:                   document.Str(transport, "borderOfficeCode"),
			TotalCustomsValuation:          buildDeclarationValuation(valuation),
			ContainerFlag:                  boolean(transport, "containerized"),
			NumberOfContainers:             integer(form, "containerCount"),
			LocationOfGoods:                document.Str(transport, "locationOfGoods"),
			WarehouseCode:                  document.Str(transport, "warehouseCode"),
			WarehouseDelay:                 integer(transport, "warehouseDelay"),
			DeferredPayment:                document.Str(financial, "deferredPayment"),
		},
		GoodsShipments:      items,
		Remittances:         buildRemittances(financial),
		SupportingDocuments: docs,
	}

	// Derived last, from the submission as it will be sent: the field is empty
	// while the digest is taken, so the identifier does not depend on itself.
	sub.Properties.NswID = nswid.For(sub, previousEdgeID)

	return sub, docs, nil
}

// buildDeclarationValuation maps the header valuation onto
// generalSegment.totalCustomsValuation. Each cost is amount + currencyCode.
// chargeAmount (Box 22, Currency & Total Amount Invoiced) comes from its own
// field, totalAmountInvoiced.
func buildDeclarationValuation(v map[string]any) Valuation {
	section := func(key string) Amount {
		s := document.Nested(v, key)
		val := number(s, "amount")
		if val == 0 {
			return Amount{Value: 0}
		}
		return Amount{Value: val, CurrencyID: document.Str(s, "currencyCode")}
	}
	invoice := document.Nested(v, "totalAmountInvoiced")
	return Valuation{
		ChargeAmount:    Amount{Value: number(invoice, "amount"), CurrencyID: document.Str(invoice, "currencyCode")},
		ExternalFreight: section("externalFreight"),
		InternalFreight: section("internalFreight"),
		Insurance:       section("insurance"),
		OtherCost:       section("otherCosts"),
		Deductions:      section("deductions"),
	}
}

// buildItemValuation maps an item line onto goodsShipments[].customsValue.
// Annex A still requires the six-part block; the form only collects
// invoiceAmount on the line, so chargeAmount is filled and the other five
// costs travel as {"value":0}.
func buildItemValuation(v map[string]any) Valuation {
	invoice := document.Nested(v, "invoiceAmount")
	return Valuation{
		ChargeAmount: Amount{Value: number(invoice, "amount"), CurrencyID: document.Str(invoice, "currencyCode")},
	}
}

func buildItems(form map[string]any) ([]GoodsItem, error) {
	raw, ok := form["items"].([]any)
	if !ok || len(raw) == 0 {
		return nil, fmt.Errorf("customs: declaration has no items")
	}

	items := make([]GoodsItem, 0, len(raw))
	for i, entry := range raw {
		m, ok := entry.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("customs: item %d is not an object", i+1)
		}

		tarif := document.Nested(m, "tarification")
		goods := document.Nested(m, "goodsDescription")
		val := document.Nested(m, "valuation")
		pkg := document.Nested(m, "packages")
		supp := document.Nested(tarif, "supplementaryUnit")

		itemValuation := buildItemValuation(val)

		items = append(items, GoodsItem{
			// Annex A requires a unique item number; position in the array is
			// the only ordering the form has, and it is what numberOfItems and
			// the errors object's segment keys are counted against.
			SequenceNumeric: i + 1,
			CustomsValue:    itemValuation,
			Commodity: Commodity{
				CommercialDescription:  document.Str(goods, "commercialDescription"),
				CommercialDescription1: document.Str(goods, "commercialDescription1"),
				CommodityDescription:   document.Str(goods, "description"),
				Classification:         document.Str(tarif, "hsCode"),
				GoodsMeasure: GoodsMeasure{
					GrossMassMeasure: Measure{Value: number(val, "grossWeight"), UnitCode: massUnit},
					NetWeightMeasure: Measure{Value: number(val, "netWeight"), UnitCode: massUnit},
					TariffQuantity: Measure{
						Value:    number(supp, "quantity"),
						UnitCode: document.Str(supp, "code"),
					},
					TariffQuantity1: optionalUnit(tarif, "supplementaryUnit1"),
					TariffQuantity2: optionalUnit(tarif, "supplementaryUnit2"),
				},
			},
			GovernmentProcedure: GovernmentProcedure{
				ExtendedProcedure: document.Str(tarif, "extendedProcedureCode"),
				NationalProcedure: document.Str(tarif, "nationalProcedureCode"),
			},
			CountryOfOriginCode: document.Str(goods, "originCountryCode"),
			GoodsPreference:     document.Str(tarif, "preferenceCode"),
			ItemPackage: Measure{
				Value:    float64(integer(pkg, "quantity")),
				UnitCode: document.Str(pkg, "kindCode"),
			},
			Bol:             document.Str(m, "bol"),
			BolSplit:        document.Str(m, "bolSplit"),
			MarksAndNumbers: document.Str(m, "marksAndNumbers"),
		})
	}
	return items, nil
}

// optionalUnit reads one of the item's optional units of measure. It is nil when
// the form carries neither a code nor a quantity, so the unit is left out of the
// payload instead of being sent empty.
func optionalUnit(tarification map[string]any, key string) *Measure {
	unit := document.Nested(tarification, key)
	code := document.Str(unit, "code")
	quantity := number(unit, "quantity")
	if code == "" && quantity == 0 {
		return nil
	}
	return &Measure{Value: quantity, UnitCode: code}
}

// massUnit is the unit the form's weight fields are captured in; the form
// labels them in kilograms and offers no unit selector.
const massUnit = "KG"

func buildRemittances(financial map[string]any) []Remittance {
	amount := number(financial, "remittanceAmount")
	currency := document.Str(financial, "remittanceCurrencyCode")
	r := Remittance{
		BankCode:       document.Str(financial, "bankCode"),
		Reference:      document.Str(financial, "bankReference"),
		TermsOfPayment: document.Str(financial, "paymentTermsCode"),
	}
	// AmountType pairs the value with its currency (§4.3). The remittance has
	// its own currency, financial.remittanceCurrencyCode; it is not the Box 22
	// invoice currency.
	if amount != 0 {
		r.RemittanceValue = Amount{Value: amount, CurrencyID: currency}
	}
	// Annex A marks the whole block mandatory, but an empty one carries no
	// information and the endpoint rejects it more clearly than a block of
	// zero values would.
	if r.BankCode == "" && r.Reference == "" && r.TermsOfPayment == "" && r.RemittanceValue.Value == 0 {
		return nil
	}
	return []Remittance{r}
}

// buildSupportDocs maps the form's supporting-document group onto Annex A
// entries. The form sends supportingDocuments as an object with two arrays:
//
//   - scannedDocuments, each an uploaded PDF, which always travel with
//     sequenceNumber 0; and
//   - metaDocuments, each a reference to a document held elsewhere, numbered
//     from 1 upward.
//
// Scanned entries come first so the array order and the fileN part numbering
// stay in step. fileName (and fileBase64) are the storage key rather than the
// trader's original filename: §6.1.2 matches part filenames against
// supportingDocuments entries one-to-one, and two files uploaded under the same
// original name would make that match ambiguous. Keys are unique by
// construction and keep the uploaded extension, so they satisfy both that rule
// and §8's PDF requirement.
//
// forVerify maps them for the verify call (§6.6), which sends no files:
// ASYCUDA only checks that each declared document code is valid and that the
// documents the declaration requires are present, and does not use fileName.
// So a scanned document is sent as its code alone, with no fileBase64 or
// fileName, and an entry that is incomplete or malformed is passed through, or
// skipped when it is not an object, instead of failing the mapping. A refusal
// here would send Customs an empty declaration; sending the entry lets it
// answer with the field-level reason a verify exists to get.
func buildSupportDocs(form map[string]any, forVerify bool) ([]SupportDoc, error) {
	group := document.Nested(form, "supportingDocuments")
	if len(group) == 0 {
		return nil, nil
	}

	scanned, err := supportDocList(group, "scannedDocuments")
	if err != nil && !forVerify {
		return nil, err
	}
	meta, err := supportDocList(group, "metaDocuments")
	if err != nil && !forVerify {
		return nil, err
	}

	docs := make([]SupportDoc, 0, len(scanned)+len(meta))

	for i, entry := range scanned {
		doc, ok, err := buildScannedDoc(entry, i, forVerify)
		if err != nil {
			return nil, err
		}
		if ok {
			docs = append(docs, doc)
		}
	}

	for i, entry := range meta {
		doc, ok, err := buildMetaDoc(entry, i, forVerify)
		if err != nil {
			return nil, err
		}
		if ok {
			docs = append(docs, doc)
		}
	}

	return docs, nil
}

// buildScannedDoc maps one scanned document: sequenceNumber is always 0 (§8).
// ok is false when the entry is to be skipped, which only happens for verify.
func buildScannedDoc(entry any, i int, forVerify bool) (doc SupportDoc, ok bool, err error) {
	m, isObject := entry.(map[string]any)
	if !isObject {
		if forVerify {
			return SupportDoc{}, false, nil
		}
		return SupportDoc{}, false, fmt.Errorf("customs: scanned document %d is not an object", i+1)
	}

	key := strings.TrimSpace(document.Str(m, "fileBase64"))
	code := document.Str(m, "documentCode")
	if forVerify {
		return SupportDoc{SequenceNumber: 0, DocumentCode: code}, true, nil
	}
	if key == "" || code == "" {
		return SupportDoc{}, false, fmt.Errorf(
			"customs: scanned document %d is missing its file or document code", i+1)
	}

	return SupportDoc{
		SequenceNumber: 0,
		DocumentCode:   code,
		FileBase64:     key,
		FileName:       key,
		storageKey:     key,
	}, true, nil
}

// buildMetaDoc maps one metadata document: sequenceNumber runs from 1 upward.
// ok is false when the entry is to be skipped, which only happens for verify.
func buildMetaDoc(entry any, i int, forVerify bool) (doc SupportDoc, ok bool, err error) {
	m, isObject := entry.(map[string]any)
	if !isObject {
		if forVerify {
			return SupportDoc{}, false, nil
		}
		return SupportDoc{}, false, fmt.Errorf("customs: meta document %d is not an object", i+1)
	}

	doc = SupportDoc{
		SequenceNumber: i + 1,
		DocumentCode:   document.Str(m, "documentCode"),
		ItemSequence:   document.Str(m, "itemSequence"),
		DocumentID:     strings.TrimSpace(document.Str(m, "documentId")),
		DateAsString:   formatDMY(document.Str(m, "dateAsString")),
	}

	// A metadata document stands in for bytes held elsewhere, so it must carry
	// the reference fields that identify the document; without them the
	// endpoint rejects it (400).
	if !forVerify && (doc.DocumentCode == "" || doc.ItemSequence == "" || doc.DocumentID == "" || doc.DateAsString == "") {
		return SupportDoc{}, false, fmt.Errorf(
			"customs: meta document %d is missing the item number, document code, reference or date it needs", i+1)
	}

	return doc, true, nil
}

// supportDocList reads one supporting-document collection. A missing field is
// an empty list. A present value that is not an array is rejected, so a
// malformed collection is not silently dropped.
func supportDocList(group map[string]any, key string) ([]any, error) {
	raw, present := group[key]
	if !present {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("customs: %s must be an array", key)
	}
	return list, nil
}

// formatDMY converts the form's ISO date (yyyy-MM-dd) to the dd/MM/yyyy Annex A
// expects for a supporting document. A value that is not that shape comes back
// empty, so the caller rejects the document instead of sending a date the
// endpoint will refuse.
func formatDMY(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return ""
	}
	return t.Format("02/01/2006")
}

// --- form accessors -------------------------------------------------------
//
// The form arrives as decoded JSON, so every value is any and every number is
// float64. These read through that without the caller repeating type
// assertions, returning the zero value for anything absent or the wrong shape.

func number(m map[string]any, key string) float64 {
	switch n := m[key].(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return 0
	}
}

func integer(m map[string]any, key string) int {
	return int(number(m, key))
}

func boolean(m map[string]any, key string) bool {
	v, _ := m[key].(bool)
	return v
}
